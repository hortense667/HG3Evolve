package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	backupTag  = "hg3-before-update-"
	packFormat = "hg3evolve-pack"
	maxDiff    = 60000 // characters of the earlier diff shown to Claude Code when redoing
)

// Result of carrying one evolution over.
type Result struct {
	Subject string
	Kind    string // same | redone | unneeded | held
}

var verdictUnneeded = regexp.MustCompile(`(?i)不要|not needed`)

// reapply puts one evolution card on top of HEAD: first mechanically (git apply
// --3way); if it does not fit, Claude Code redoes it from the request.
func (e *Engine) reapply(c Card, patch, kind string) string {
	e.log("▶ "+c.Subject, "sys")
	tmp, err := os.CreateTemp("", "hg3evolve-*.patch")
	if err != nil {
		panic(err)
	}
	tmp.WriteString(patch)
	tmp.Close()
	defer os.Remove(tmp.Name())

	if strings.TrimSpace(patch) != "" {
		// applies cleanly in reverse = the change is already there
		if e.ok("apply", "--reverse", "--check", "--whitespace=nowarn", tmp.Name()) {
			return "unneeded"
		}
		if e.ok("apply", "--3way", "--index", "--whitespace=nowarn", tmp.Name()) {
			e.guard(false)
			e.must("add", "-A")
			if e.must("diff", "--cached", "--name-only") == "" {
				e.discard()
				return "unneeded"
			}
			e.commitCard(c.Request, kind, Report{Changed: c.Changed, Risks: c.Risks}, "applied as is")
			return "same"
		}
	}
	e.discard()

	notes := ""
	if c.Changed != "" {
		notes += P(e.Lang, "thenChanged", c.Changed)
	}
	if c.Risks != "" {
		notes += P(e.Lang, "thenRisks", c.Risks)
	}
	diff := patch
	if len(diff) > maxDiff {
		diff = diff[:maxDiff] + "\n…"
	}
	code, final := e.RunClaude(P(e.Lang, "reapply", orQ(e.Version()), orQ(c.Base), c.Request, notes, diff))
	if code != 0 {
		e.discard()
		return "held"
	}
	e.guard(false)
	e.must("add", "-A")
	r := ParseReport(final)
	if e.must("diff", "--cached", "--name-only") == "" {
		e.discard()
		if verdictUnneeded.MatchString(r.Verdict) {
			return "unneeded"
		}
		return "held"
	}
	e.commitCard(c.Request, kind, r, "redone by Claude Code")
	return "redone"
}

func (e *Engine) reportResults(results []Result) {
	marks := map[string]string{"same": "✔", "redone": "✎", "unneeded": "－", "held": "✖"}
	names := map[string]string{"same": "same", "redone": "redone", "unneeded": "unneeded", "held": "held"}
	held := false
	for _, r := range results {
		text := fmt.Sprintf("%s %s: %s", marks[r.Kind], T(e.Lang, names[r.Kind]), r.Subject)
		if r.Kind == "held" {
			held = true
			e.log(text, "error")
		} else {
			e.log(text, "sys")
		}
	}
	if held {
		e.log(T(e.Lang, "heldHint"), "error")
	}
}

// UpdateOverwrite carries evolutions over to the new version that was copied
// over the app folder.
func (e *Engine) UpdateOverwrite() error {
	tmp, err := e.snapshotOverwrite()
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	_, err = e.UpdateFrom(tmp)
	return err
}

// snapshotOverwrite copies the new version (as it was copied over the app
// folder) to a temporary folder, and puts the app folder back as it was.
func (e *Engine) snapshotOverwrite() (string, error) {
	tmp, err := os.MkdirTemp("", "hg3evolve-new-")
	if err != nil {
		return "", err
	}
	dir := e.Cfg.AppDir()
	// files added by evolutions and left untouched by the copy are not part of the new version
	added := map[string]bool{}
	for _, f := range strings.Split(e.must("diff", "--name-only", "--diff-filter=A", e.base(), "HEAD"), "\n") {
		added[f] = true
	}
	modified := map[string]bool{}
	for _, f := range strings.Split(e.must("diff", "--name-only", "HEAD"), "\n") {
		modified[f] = true
	}
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		r := filepath.ToSlash(rel)
		if r == ".git" {
			return filepath.SkipDir
		}
		if d.IsDir() || (added[r] && !modified[r]) {
			return nil
		}
		return copyFile(p, filepath.Join(tmp, rel))
	})
	if err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	e.discard()
	return tmp, nil
}

// UpdateFrom makes the new version (a folder with the new app files) the new
// Generation 0 and carries the evolutions over onto it.
func (e *Engine) UpdateFrom(newDir string) ([]Result, error) {
	newVer := ""
	if e.Cfg.Version != "" {
		raw, err := os.ReadFile(filepath.Join(newDir, e.Cfg.Version))
		if err != nil {
			return nil, errors.New(T(e.Lang, "noManifest", newDir))
		}
		newVer = versionOf(raw)
	}
	oldVer, oldBase := e.BaseVersion(), e.base()
	if newVer != "" && newVer == oldVer {
		return nil, errors.New(T(e.Lang, "sameVersion", newVer))
	}
	evolutions := []string{}
	if out := e.must("rev-list", "--reverse", oldBase+"..HEAD"); out != "" {
		evolutions = strings.Split(out, "\n")
	}
	branch := e.must("rev-parse", "--abbrev-ref", "HEAD")
	tag := backupTag + time.Now().Format("20060102-150405")
	e.must("tag", "-a", tag, "-m", oldBase, "HEAD") // for rollback: the message is the old Generation 0
	e.log(T(e.Lang, "carryStart", orQ(oldVer), orQ(newVer), len(evolutions)), "sys")

	results, err := func() (res []Result, err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("%v", r)
			}
		}()
		return e.updateFrom(newDir, newVer, oldVer, oldBase, evolutions, branch)
	}()
	if err != nil {
		// failed or stopped half way: put everything back as before
		e.git("reset", "-q", "--hard")
		if branch != "HEAD" {
			e.git("checkout", "-q", "-f", branch)
		}
		e.git("reset", "-q", "--hard", tag)
		e.git("clean", "-q", "-fd")
		e.git("config", "hg3.base", oldBase)
		e.git("tag", "-d", tag)
		return nil, err
	}
	return results, nil
}

func (e *Engine) updateFrom(newDir, newVer, oldVer, oldBase string, evolutions []string, branch string) ([]Result, error) {
	dir := e.Cfg.AppDir()
	gitignore, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	// the new Generation 0: next to the old one, the new app files plus the "?"
	e.must("checkout", "-q", "--detach", oldBase)
	entries, _ := os.ReadDir(dir)
	for _, en := range entries {
		if en.Name() != ".git" {
			os.RemoveAll(filepath.Join(dir, en.Name()))
		}
	}
	if err := copyDir(newDir, dir, map[string]bool{".git": true}); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitignore")); os.IsNotExist(err) && gitignore != nil {
		os.WriteFile(filepath.Join(dir, ".gitignore"), gitignore, 0o644)
	}
	e.guard(true)
	e.must("add", "-A")
	e.must("commit", "-q", "--allow-empty", "-m", T(e.Lang, "gen0", e.Cfg.DisplayName(e.Lang), newVer),
		"-m", fmt.Sprintf("HG3-Base: %s\nHG3-Kind: base\nHG3-Note: update from %s", newVer, oldVer))
	e.must("config", "hg3.base", e.must("rev-parse", "HEAD"))
	e.writeHistory("")
	e.must("add", "-A")
	e.must("commit", "-q", "--amend", "--no-edit")
	e.must("config", "hg3.base", e.must("rev-parse", "HEAD"))

	results := []Result{}
	for _, c := range evolutions {
		if e.cancelled.Load() {
			return nil, errors.New(T(e.Lang, "cancelled"))
		}
		card := e.ReadCard(c)
		results = append(results, Result{card.Subject, e.reapply(card, e.patch(c), "carried")})
	}
	if e.cancelled.Load() {
		return nil, errors.New(T(e.Lang, "cancelled"))
	}
	if branch == "HEAD" {
		branch = "master"
	}
	e.must("checkout", "-q", "-B", branch)
	e.reportResults(results)
	return results, nil
}

// RollbackUpdate undoes the latest carry-over.
func (e *Engine) RollbackUpdate() (string, error) {
	tags := []string{}
	for _, t := range strings.Split(e.must("tag", "--list", backupTag+"*"), "\n") {
		if t != "" {
			tags = append(tags, t)
		}
	}
	if len(tags) == 0 {
		return "", errors.New(T(e.Lang, "noRollback"))
	}
	sort.Strings(tags)
	tag := tags[len(tags)-1]
	oldBase := strings.TrimSpace(e.must("tag", "-l", "--format=%(contents)", tag))
	e.must("reset", "-q", "--hard", tag)
	e.must("clean", "-q", "-fd")
	e.must("config", "hg3.base", oldBase)
	e.must("tag", "-d", tag)
	return tag, nil
}

// ---------- evolution packs ----------

type pack struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	App     string `json:"app,omitempty"`
	Base    string `json:"base"`
	Items   []Card `json:"items"`
}

// ExportPack writes the evolutions of this version to a file (default: Downloads).
func (e *Engine) ExportPack(path string) (string, int, error) {
	p := pack{Format: packFormat, Version: 1, App: e.Cfg.Name, Base: e.BaseVersion()}
	if out := e.must("rev-list", "--reverse", e.base()+"..HEAD"); out != "" {
		for _, c := range strings.Split(out, "\n") {
			card := e.ReadCard(c)
			card.Patch = e.patch(c)
			p.Items = append(p.Items, card)
		}
	}
	if len(p.Items) == 0 {
		return "", 0, errors.New(T(e.Lang, "nothingToExport"))
	}
	if path == "" {
		home, _ := os.UserHomeDir()
		dir := filepath.Join(home, "Downloads")
		os.MkdirAll(dir, 0o755)
		safe := regexp.MustCompile(`[\\/:*?"<>|\s]+`).ReplaceAllString(e.Cfg.Name, "_")
		path = filepath.Join(dir, fmt.Sprintf("%s-evolutions-%s-%s.json", safe, orQ(p.Base), time.Now().Format("20060102-1504")))
	}
	raw, _ := json.MarshalIndent(p, "", " ")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return "", 0, err
	}
	return path, len(p.Items), nil
}

// ExportApp writes the app as it is now (the current generation) to a zip, for
// handing to people who just want to use it. The rules for Claude Code and the
// history stay behind. Default: Downloads.
func (e *Engine) ExportApp(path string) (string, error) {
	safe := regexp.MustCompile(`[\\/:*?"<>|\s]+`).ReplaceAllString(e.Cfg.Name, "_")
	if path == "" {
		home, _ := os.UserHomeDir()
		dir := filepath.Join(home, "Downloads")
		os.MkdirAll(dir, 0o755)
		v := ""
		if ver := e.Version(); ver != "" {
			v = "-" + ver
		}
		path = filepath.Join(dir, fmt.Sprintf("%s%s-gen%d-%s.zip", safe, v, e.Generation(), time.Now().Format("20060102-1504")))
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	_, err = e.git("archive", "--format=zip", "-o", abs, "--prefix="+safe+"/", "HEAD", "--", ".",
		":(exclude)CLAUDE.md", ":(exclude)"+e.Cfg.History, ":(exclude).gitignore")
	if err != nil {
		return "", err
	}
	return abs, nil
}

// ImportPack puts the evolutions of a pack on top of the app, one generation each.
func (e *Engine) ImportPack(raw []byte) ([]Result, error) {
	var p pack
	if json.Unmarshal(raw, &p) != nil || (p.Format != packFormat && p.Format != "hg3word-evolutions") {
		return nil, errors.New(T(e.Lang, "notPack"))
	}
	results := []Result{}
	for _, c := range p.Items {
		if e.cancelled.Load() {
			break
		}
		if c.Base == "" {
			c.Base = p.Base
		}
		if c.Request == "" {
			c.Request = c.Subject
		}
		results = append(results, Result{c.Subject, e.reapply(c, c.Patch, "imported")})
	}
	e.reportResults(results)
	return results, nil
}
