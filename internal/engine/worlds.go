package engine

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Worlds: named copies of the app, each with its own generations ("Save as",
// "Open", "New"). Used when evolve.json sets "worlds" (a folder). A named world
// is saved again after every evolution, undo, carry-over and import.

type WorldInfo struct {
	Name       string `json:"name"`
	Generation int    `json:"generation"`
	Updated    int64  `json:"updated"` // ms since 1970
}

func (e *Engine) worldsDir() string { return e.Cfg.path(e.Cfg.Worlds) }

func (e *Engine) worldNameFile() string {
	return filepath.Join(e.Cfg.AppDir(), ".git", "hg3evolve-world")
}

// CurrentWorld is the name of the world open now ("" if not saved under a name).
func (e *Engine) CurrentWorld() string {
	for _, f := range []string{e.worldNameFile(), filepath.Join(e.Cfg.AppDir(), ".git", "hg3world-name")} {
		if raw, err := os.ReadFile(f); err == nil {
			if n := strings.TrimSpace(string(raw)); n != "" {
				return n
			}
		}
	}
	return ""
}

func (e *Engine) setCurrentWorld(name string) {
	os.Remove(filepath.Join(e.Cfg.AppDir(), ".git", "hg3world-name"))
	if name == "" {
		os.Remove(e.worldNameFile())
		return
	}
	os.WriteFile(e.worldNameFile(), []byte(name), 0o644)
}

var badWorldChars = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]`)

// CleanWorldName makes a name safe as a folder name ("" if nothing is left).
func CleanWorldName(n string) string {
	n = badWorldChars.ReplaceAllString(n, "_")
	n = strings.Trim(n, ". \t")
	if r := []rune(n); len(r) > 60 {
		n = string(r[:60])
	}
	return n
}

func (e *Engine) worldDir(name string) string { return filepath.Join(e.worldsDir(), name) }

// ListWorlds: the saved worlds, the most recently changed first.
func (e *Engine) ListWorlds() []WorldInfo {
	out := []WorldInfo{}
	entries, err := os.ReadDir(e.worldsDir())
	if err != nil {
		return out
	}
	for _, d := range entries {
		if !d.IsDir() {
			continue
		}
		c := *e.Cfg
		c.App = e.worldDir(d.Name())
		w := &Engine{Cfg: &c, Lang: e.Lang}
		info := WorldInfo{Name: d.Name()}
		func() {
			defer func() { recover() }()
			info.Generation = w.Generation()
			t, _ := strconv.ParseInt(w.must("log", "-1", "--format=%ct"), 10, 64)
			info.Updated = t * 1000
		}()
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated > out[j].Updated })
	return out
}

// SaveWorld saves the app, with its generations, under a name.
func (e *Engine) SaveWorld(name string) error {
	if name = CleanWorldName(name); name == "" {
		return errors.New(T(e.Lang, "badName"))
	}
	os.MkdirAll(e.worldsDir(), 0o755)
	e.setCurrentWorld(name)
	dst := e.worldDir(name)
	if err := removeAll(dst); err != nil {
		return err
	}
	return copyDir(e.Cfg.AppDir(), dst, nil)
}

// autoSave saves the world open now again, if it has a name.
func (e *Engine) autoSave() {
	if e.Cfg.Worlds == "" {
		return
	}
	if n := e.CurrentWorld(); n != "" {
		if err := e.SaveWorld(n); err != nil {
			e.log(err.Error(), "error")
		}
	}
}

// OpenWorld replaces the app with a saved world (the one open now is saved first).
func (e *Engine) OpenWorld(name string) error {
	name = CleanWorldName(name)
	if _, err := os.Stat(e.worldDir(name)); name == "" || err != nil {
		return errors.New(T(e.Lang, "noWorld", name))
	}
	e.autoSave()
	if err := e.replaceApp(e.worldDir(name)); err != nil {
		return err
	}
	e.setCurrentWorld(name)
	return nil
}

// NewWorld starts again from the template (Generation 0); the one open now is saved first.
func (e *Engine) NewWorld() error {
	if e.Cfg.Template == "" {
		return errors.New("evolve.json: \"template\" is needed for a new world")
	}
	e.autoSave()
	return e.replaceApp("")
}

// DeleteWorld removes a saved world. If it is the one open now, the app stays, without a name.
func (e *Engine) DeleteWorld(name string) error {
	name = CleanWorldName(name)
	if name == "" {
		return errors.New(T(e.Lang, "badName"))
	}
	if e.CurrentWorld() == name {
		e.setCurrentWorld("")
	}
	return removeAll(e.worldDir(name))
}

func (e *Engine) replaceApp(from string) error {
	if err := removeAll(e.Cfg.AppDir()); err != nil {
		return err
	}
	if from != "" {
		if err := copyDir(from, e.Cfg.AppDir(), nil); err != nil {
			return err
		}
	}
	return e.ensureRepo()
}

// removeAll also removes read-only files (git objects on Windows).
func removeAll(dir string) error {
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return nil
	}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			os.Chmod(p, 0o666)
		}
		return nil
	})
	return os.RemoveAll(dir)
}
