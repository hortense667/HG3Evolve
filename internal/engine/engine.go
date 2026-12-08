package engine

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

// Msg is what goes between the "?" and the engine (JSON objects).
type Msg = map[string]any

// Engine evolves one app. Send delivers messages to the "?" (or the console).
type Engine struct {
	Cfg  *Config
	Lang string
	Send func(Msg)

	mu        sync.Mutex
	claudePID int
	cancelled atomic.Bool
	// RunClaude can be replaced in tests.
	RunClaude func(prompt string) (int, string)
}

func New(cfg *Config, send func(Msg)) (*Engine, error) {
	e := &Engine{Cfg: cfg, Lang: cfg.Language, Send: send}
	e.RunClaude = e.runClaude
	if err := e.ensureRepo(); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *Engine) log(text string, kind string) {
	m := Msg{"type": "log", "text": text}
	if kind != "" {
		m[kind] = true
	}
	e.Send(m)
}

func (e *Engine) errorMsg(text string) { e.Send(Msg{"type": "error", "text": text}) }

// ---------- version ----------

func versionOf(raw []byte) string {
	var m map[string]any
	if json.Unmarshal(trimBOM(raw), &m) != nil {
		return ""
	}
	v, _ := m["version"].(string)
	return v
}

// Version of the app as it is now in the folder.
func (e *Engine) Version() string {
	if e.Cfg.Version == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(e.Cfg.AppDir(), e.Cfg.Version))
	if err != nil {
		return ""
	}
	return versionOf(raw)
}

// BaseVersion is the version of Generation 0.
func (e *Engine) BaseVersion() string {
	if e.Cfg.Version == "" {
		return ""
	}
	out, err := e.git("show", e.base()+":"+e.Cfg.Version)
	if err != nil {
		return ""
	}
	return versionOf([]byte(out))
}

// PendingUpdate is the version copied over the app folder, if any: the folder
// has unrecorded changes and its version differs from Generation 0's.
func (e *Engine) PendingUpdate() string {
	if e.Cfg.Version == "" || !e.dirty() {
		return ""
	}
	if v := e.Version(); v != "" && v != e.BaseVersion() {
		return v
	}
	return ""
}

func (e *Engine) writeHistory(extra string) {
	name := e.Cfg.DisplayName(e.Lang)
	lines := []string{T(e.Lang, "historyHead"), "", T(e.Lang, "historyGen0", name, e.BaseVersion())}
	subjects := []string{}
	if e.ok("rev-parse", "--verify", "HEAD") {
		subjects = e.HistoryLines()[1:]
	}
	if extra != "" {
		subjects = append(subjects, extra)
	}
	for i, s := range subjects {
		lines = append(lines, T(e.Lang, "historyGen", i+1, s))
	}
	os.WriteFile(filepath.Join(e.Cfg.AppDir(), e.Cfg.History), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

// ---------- lock: one evolution at a time, across processes ----------

type lockInfo struct {
	Host   int `json:"host"`
	Claude int `json:"claude,omitempty"`
}

func (e *Engine) lockPath() string { return filepath.Join(e.Cfg.AppDir(), ".git", "hg3-evolve.lock") }

func (e *Engine) readLock() *lockInfo {
	raw, err := os.ReadFile(e.lockPath())
	if err != nil {
		return nil
	}
	var l lockInfo
	if json.Unmarshal(raw, &l) != nil {
		return nil
	}
	return &l
}

// Running is true while some process is evolving this app.
func (e *Engine) Running() bool {
	l := e.readLock()
	if l == nil {
		return false
	}
	if pidAlive(l.Host) {
		return true
	}
	// the previous evolution was cut off: stop the Claude Code left behind
	killTree(l.Claude)
	os.Remove(e.lockPath())
	return false
}

func (e *Engine) takeLock() bool {
	if e.Running() {
		return false
	}
	f, err := os.OpenFile(e.lockPath(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return false
	}
	json.NewEncoder(f).Encode(lockInfo{Host: os.Getpid()})
	f.Close()
	return true
}

func (e *Engine) setLockClaude(pid int) {
	raw, _ := json.Marshal(lockInfo{Host: os.Getpid(), Claude: pid})
	os.WriteFile(e.lockPath(), raw, 0o644)
}

func (e *Engine) releaseLock() { os.Remove(e.lockPath()) }

// HoldsLock is true while this process is evolving (used to wait before exiting).
func (e *Engine) HoldsLock() bool {
	l := e.readLock()
	return l != nil && l.Host == os.Getpid()
}

// Cancel stops the running Claude Code and any carry-over in progress.
func (e *Engine) Cancel() {
	e.cancelled.Store(true)
	e.mu.Lock()
	pid := e.claudePID
	e.mu.Unlock()
	killTree(pid)
}

// ---------- the commands ----------

// Handle runs one command from the "?". Long work runs in the background.
func (e *Engine) Handle(m Msg) {
	if l, _ := m["lang"].(string); l == "ja" || l == "en" {
		e.Lang = l
	}
	defer func() {
		if r := recover(); r != nil {
			e.errorMsg(fmt.Sprint(r))
		}
	}()
	switch cmd, _ := m["cmd"].(string); cmd {
	case "status":
		running := e.Running()
		pending := ""
		if !running {
			pending = e.PendingUpdate()
		}
		st := Msg{"type": "status", "running": running, "generation": e.Generation(), "version": e.Version(),
			"pendingUpdate": pending, "name": e.Cfg.DisplayName(e.Lang)}
		if e.Cfg.Worlds != "" {
			st["world"] = e.CurrentWorld()
		}
		e.Send(st)
	case "history":
		e.Send(Msg{"type": "history", "log": e.HistoryLines()})
	case "evolve":
		req, _ := m["request"].(string)
		req = strings.TrimSpace(req)
		if req == "" {
			e.errorMsg(T(e.Lang, "empty"))
			return
		}
		errs := []string{}
		if list, ok := m["errors"].([]any); ok {
			for _, x := range list {
				errs = append(errs, fmt.Sprint(x))
			}
		}
		go e.Evolve(req, errs)
	case "cancel":
		e.Cancel()
	case "undo":
		e.Send(e.Undo())
	case "update":
		if e.PendingUpdate() == "" {
			e.errorMsg(T(e.Lang, "noPending"))
			return
		}
		go e.LongJob(T(e.Lang, "jobUpdate"), e.UpdateOverwrite)
	case "export":
		path, n, err := e.ExportPack("")
		if err != nil {
			e.errorMsg(err.Error())
		} else {
			e.log(T(e.Lang, "exported", n, path), "sys")
		}
	case "worlds":
		e.Send(Msg{"type": "worlds", "current": e.CurrentWorld(), "worlds": e.ListWorlds()})
	case "worldSave", "worldOpen", "worldNew", "worldDelete":
		e.worldCmd(cmd, m)
	case "share":
		path, err := e.ExportApp("")
		if err != nil {
			e.errorMsg(err.Error())
		} else {
			e.log(T(e.Lang, "sharedApp", path), "sys")
		}
	case "import":
		text, _ := m["text"].(string)
		go e.LongJob(T(e.Lang, "jobImport"), func() error { _, err := e.ImportPack([]byte(text)); return err })
	default:
		e.errorMsg(T(e.Lang, "unknown", cmd))
	}
}

// worldCmd: save as / open / new / delete a world.
func (e *Engine) worldCmd(cmd string, m Msg) {
	if e.Cfg.Worlds == "" {
		e.errorMsg(T(e.Lang, "unknown", cmd))
		return
	}
	if e.Running() {
		e.errorMsg(T(e.Lang, "busy"))
		return
	}
	name, _ := m["name"].(string)
	var err error
	switch cmd {
	case "worldSave":
		if err = e.SaveWorld(name); err == nil {
			e.log(T(e.Lang, "worldSaved", CleanWorldName(name)), "sys")
		}
	case "worldOpen":
		err = e.OpenWorld(name)
	case "worldNew":
		err = e.NewWorld()
	case "worldDelete":
		err = e.DeleteWorld(name)
	}
	if err != nil {
		e.errorMsg(err.Error())
		return
	}
	e.Send(Msg{"type": "worlds", "current": e.CurrentWorld(), "worlds": e.ListWorlds()})
	if cmd == "worldOpen" || cmd == "worldNew" {
		e.Send(Msg{"type": "done", "ok": true, "changed": true, "switched": true, "world": e.CurrentWorld(),
			"generation": e.Generation(), "version": e.Version(), "fullReload": true})
	}
}

// Evolve asks Claude Code for one change and records it as a generation.
func (e *Engine) Evolve(request string, errs []string) {
	if !e.takeLock() {
		e.errorMsg(T(e.Lang, "busy"))
		return
	}
	defer e.releaseLock()
	defer func() {
		if r := recover(); r != nil {
			func() { defer func() { recover() }(); e.discard() }()
			e.Send(Msg{"type": "done", "ok": false, "changed": false, "error": fmt.Sprint(r)})
		}
	}()
	if v := e.PendingUpdate(); v != "" { // do not throw away a new version as "unfinished"
		e.errorMsg(T(e.Lang, "overwritten", v))
		e.Send(Msg{"type": "status", "running": false, "pendingUpdate": v})
		return
	}
	if e.dirty() {
		e.log(T(e.Lang, "leftover"), "sys")
		e.discard()
	}
	before := e.must("rev-parse", "HEAD")
	prompt := P(e.Lang, "evolve", request)
	if len(errs) > 0 {
		if len(errs) > 10 {
			errs = errs[len(errs)-10:]
		}
		prompt += P(e.Lang, "errors", strings.Join(errs, "\n"))
	}
	prompt += P(e.Lang, "report")
	e.Send(Msg{"type": "status", "running": true, "request": request})
	code, final := e.RunClaude(prompt)
	if code != 0 {
		e.discard()
		e.Send(Msg{"type": "done", "ok": false, "changed": false, "generation": e.Generation()})
		return
	}
	e.guard(false)
	e.must("add", "-A")
	changed := e.dirty()
	r := ParseReport(final)
	if changed {
		e.commitCard(request, "evolve", r, "")
		e.autoSave()
	}
	files := []string{}
	if changed {
		files = e.changedBetween(before, "HEAD")
	}
	risks := ""
	if changed && !NoRisk(r.Risks) {
		risks = r.Risks
	}
	e.Send(Msg{"type": "done", "ok": true, "changed": changed, "generation": e.Generation(), "version": e.Version(),
		"files": files, "fullReload": e.fullReload(files), "risks": risks})
}

// Undo goes back one generation.
func (e *Engine) Undo() Msg {
	if e.Running() {
		return Msg{"type": "error", "text": T(e.Lang, "busy")}
	}
	if v := e.PendingUpdate(); v != "" {
		return Msg{"type": "error", "text": T(e.Lang, "overwritten", v)}
	}
	if e.Generation() == 0 {
		return Msg{"type": "error", "text": T(e.Lang, "noMore")}
	}
	files := e.changedBetween("HEAD~1", "HEAD")
	e.must("reset", "-q", "--hard", "HEAD~1")
	e.autoSave()
	return Msg{"type": "done", "ok": true, "changed": true, "undo": true, "generation": e.Generation(),
		"version": e.Version(), "files": files, "fullReload": e.fullReload(files)}
}

// LongJob runs carry-over or import with the lock, then reports like an evolution.
func (e *Engine) LongJob(name string, fn func() error) {
	if !e.takeLock() {
		e.errorMsg(T(e.Lang, "busy"))
		return
	}
	defer e.releaseLock()
	e.cancelled.Store(false)
	before := e.must("rev-parse", "HEAD")
	e.Send(Msg{"type": "status", "running": true, "request": name})
	err := func() (err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("%v", r)
			}
		}()
		return fn()
	}()
	if err != nil {
		func() { defer func() { recover() }(); e.discard() }()
		e.Send(Msg{"type": "done", "ok": false, "changed": false, "error": err.Error(), "generation": e.Generation()})
		return
	}
	files := e.changedBetween(before, "HEAD")
	e.autoSave()
	e.Send(Msg{"type": "done", "ok": true, "changed": len(files) > 0, "generation": e.Generation(),
		"version": e.Version(), "files": files, "fullReload": true, "job": name})
}

// ---------- files ----------

// copyDir copies src into dst (skipping names in skip at the top level).
func copyDir(src, dst string, skip map[string]bool) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		if skip[strings.Split(filepath.ToSlash(rel), "/")[0]] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(p, target)
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	os.MkdirAll(filepath.Dir(dst), 0o755)
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
