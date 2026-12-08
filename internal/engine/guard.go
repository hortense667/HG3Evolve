package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

)

// guard keeps the app able to evolve after Claude Code has changed it:
// the "?" (shell and its <script> line), CLAUDE.md, protected paths, the
// history file, and checks for the kind of app. fresh=true is used when
// making Generation 0 (nothing to restore from the previous generation).
func (e *Engine) guard(fresh bool) {
	dir := e.Cfg.AppDir()
	if e.Cfg.Shell != "" {
		os.WriteFile(filepath.Join(dir, e.Cfg.Shell), e.ShellScript("native"), 0o644)
	}
	rules := baseRules(e.Cfg.Language)
	if extra, err := os.ReadFile(e.Cfg.path(e.Cfg.Rules)); err == nil {
		rules += "\n---\n\n" + string(extra)
	}
	os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(rules), 0o644)

	if !fresh {
		for _, p := range e.Cfg.Protect {
			e.git("checkout", "HEAD", "--", p)
			e.git("clean", "-q", "-fd", "--", p)
		}
	}
	for _, in := range e.Cfg.Inject {
		e.ensureInject(in)
	}
	if e.Cfg.Preset == "chrome-extension" {
		e.guardExtension()
	}
	if !fresh {
		e.git("checkout", "HEAD", "--", e.Cfg.History)
	}
}

func (e *Engine) ensureInject(in Inject) {
	path := filepath.Join(e.Cfg.AppDir(), in.File)
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	text := string(raw)
	nl := "\n"
	if strings.Contains(text, "\r\n") {
		nl = "\r\n"
	}
	if in.Where == "first-line" {
		if strings.HasPrefix(text, in.Text) {
			return
		}
		text = in.Text + nl + strings.ReplaceAll(strings.ReplaceAll(text, in.Text+nl, ""), in.Text, "")
	} else {
		if strings.Contains(text, in.Text) {
			return
		}
		done := false
		for _, a := range in.After {
			if i := strings.Index(text, a); i >= 0 {
				text = text[:i+len(a)] + in.Text + text[i+len(a):]
				done = true
				break
			}
		}
		if !done {
			text = in.Text + text
		}
	}
	os.WriteFile(path, []byte(text), 0o644)
}

// guardExtension: checks a Chrome extension (Manifest V3) needs to keep loading.
func (e *Engine) guardExtension() {
	dir := e.Cfg.AppDir()
	path := filepath.Join(dir, "manifest.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var m map[string]any
	if json.Unmarshal(trimBOM(raw), &m) != nil {
		// a broken manifest stops the extension from starting: take the previous one
		e.git("checkout", "HEAD", "--", "manifest.json")
		raw, _ = os.ReadFile(path)
		if json.Unmarshal(trimBOM(raw), &m) != nil {
			return
		}
	}
	perms, _ := m["permissions"].([]any)
	have := map[string]bool{}
	for _, p := range perms {
		if s, ok := p.(string); ok {
			have[s] = true
		}
	}
	missing := false
	for _, p := range e.Cfg.Permissions {
		if !have[p] {
			perms = append(perms, p)
			missing = true
		}
	}
	if missing {
		m["permissions"] = perms
		nl := "\n"
		if strings.Contains(string(raw), "\r\n") {
			nl = "\r\n"
		}
		out, _ := json.MarshalIndent(m, "", "  ")
		os.WriteFile(path, []byte(strings.ReplaceAll(string(out), "\n", nl)+nl), 0o644)
	}
	// files the manifest points to must exist
	var refs []string
	add := func(v any) {
		if s, ok := v.(string); ok && s != "" {
			refs = append(refs, s)
		}
	}
	add(m["options_page"])
	if bg, ok := m["background"].(map[string]any); ok {
		add(bg["service_worker"])
	}
	if icons, ok := m["icons"].(map[string]any); ok {
		for _, v := range icons {
			add(v)
		}
	}
	if act, ok := m["action"].(map[string]any); ok {
		if icons, ok := act["default_icon"].(map[string]any); ok {
			for _, v := range icons {
				add(v)
			}
		}
	}
	for _, r := range refs {
		if _, err := os.Stat(filepath.Join(dir, r)); os.IsNotExist(err) {
			e.git("checkout", "HEAD", "--", r)
		}
	}
	// names starting with "_" stop Chrome from loading the extension (_locales is allowed)
	var bad []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		first := strings.Split(filepath.ToSlash(rel), "/")[0]
		if first == ".git" || first == "_locales" {
			if d.IsDir() && rel != "." {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), "_") {
			bad = append(bad, p)
			if d.IsDir() {
				return filepath.SkipDir
			}
		}
		return nil
	})
	sort.Slice(bad, func(i, j int) bool { return len(bad[i]) > len(bad[j]) })
	for _, p := range bad {
		os.RemoveAll(p)
	}
}

func trimBOM(b []byte) []byte { return []byte(strings.TrimPrefix(string(b), string([]byte{0xEF, 0xBB, 0xBF}))) }

// Guard puts the "?" and the rules back into the app now (without recording).
func (e *Engine) Guard() { e.guard(false) }
