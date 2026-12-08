package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// These tests never start the real Claude Code: RunClaude is replaced by a
// stub that edits files the way Claude Code would and returns a report.

type rec struct {
	mu   sync.Mutex
	msgs []Msg
}

func (r *rec) send(m Msg) { r.mu.Lock(); r.msgs = append(r.msgs, m); r.mu.Unlock() }
func (r *rec) last(typ string) Msg {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.msgs) - 1; i >= 0; i-- {
		if r.msgs[i]["type"] == typ {
			return r.msgs[i]
		}
	}
	return nil
}
func (r *rec) text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var b strings.Builder
	for _, m := range r.msgs {
		if t, ok := m["text"].(string); ok {
			b.WriteString(t + "\n")
		}
	}
	return b.String()
}

func write(t *testing.T, path, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
func read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// filler keeps the changes apart, so git can merge them line by line
func filler(tag string) string {
	s := ""
	for i := 0; i < 5; i++ {
		s += "// " + tag + " " + string(rune('a'+i)) + "\n"
	}
	return s
}

var appJS1 = "// app\n" + filler("x") + "function title() { return 'Hello'; }\n" + filler("y") +
	"function color() { return 'black'; }\n" + filler("z") + "function size() { return 12; }\n" + filler("v")

// setup: a template app (version 1.0) and its evolve.json.
func setup(t *testing.T, lang string) (*Engine, *rec, string) {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(root, "template", "manifest.json"), `{"name":"demo","version":"1.0"}`)
	write(t, filepath.Join(root, "template", "index.html"), "<html>\n<head>\n<title>demo</title>\n</head>\n<body></body>\n</html>\n")
	write(t, filepath.Join(root, "template", "app.js"), appJS1)
	write(t, filepath.Join(root, "EVOLVE.md"), "# demo rules\n")
	cfg := `{"name":"Demo","nameJa":"デモ","app":"app","template":"template","version":"manifest.json","language":"` + lang + `",
	  "shell":"evolve.js","protect":["lib"],
	  "inject":[{"file":"index.html","text":"<script src=\"evolve.js\"></script>","after":["<head>\n"]}]}`
	write(t, filepath.Join(root, "evolve.json"), cfg)
	c, err := LoadConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	r := &rec{}
	e, err := New(c, r.send)
	if err != nil {
		t.Fatal(err)
	}
	e.RunClaude = func(string) (int, string) { t.Fatal("Claude Code called unexpectedly"); return 1, "" }
	return e, r, root
}

func report(changed, risks string) string {
	return "Done.\n[What changed]\n" + changed + "\n[What could go wrong]\n" + risks + "\n"
}

// replaceIn returns a stub that replaces old with new in app.js.
func replaceIn(e *Engine, old, new, risks string) func(string) (int, string) {
	return func(string) (int, string) {
		p := filepath.Join(e.Cfg.AppDir(), "app.js")
		raw, _ := os.ReadFile(p)
		os.WriteFile(p, []byte(strings.Replace(string(raw), old, new, 1)), 0o644)
		return 0, report("replaced "+old, risks)
	}
}

func TestGenerationZero(t *testing.T) {
	e, _, _ := setup(t, "en")
	app := e.Cfg.AppDir()
	if g := e.Generation(); g != 0 {
		t.Fatalf("generation %d", g)
	}
	if !strings.Contains(read(t, filepath.Join(app, "index.html")), "<head>\n<script src=\"evolve.js\"></script>") {
		t.Fatal("inject missing")
	}
	js := read(t, filepath.Join(app, "evolve.js"))
	if !strings.HasPrefix(js, "self.HG3EVOLVE_CONFIG = ") || !strings.Contains(js, `"transport":"native"`) {
		t.Fatal("shell not written with its settings")
	}
	if !strings.Contains(read(t, filepath.Join(app, "CLAUDE.md")), "# demo rules") {
		t.Fatal("CLAUDE.md lacks EVOLVE.md")
	}
	if e.dirty() {
		t.Fatal("Generation 0 left the folder dirty: " + e.must("status", "--porcelain"))
	}
	if v := e.Version(); v != "1.0" {
		t.Fatal("version " + v)
	}
}

func TestEvolveGuardUndo(t *testing.T) {
	e, r, _ := setup(t, "en")
	app := e.Cfg.AppDir()
	e.RunClaude = func(p string) (int, string) {
		if !strings.Contains(p, "make it blue") || !strings.Contains(p, "TypeError: x") {
			t.Error("prompt lacks the request or the errors")
		}
		replaceIn(e, "'black'", "'blue'", "- Text may be hard to read")(p)
		// things Claude should not do; the guard puts them back
		os.Remove(filepath.Join(app, "evolve.js"))
		html := read(t, filepath.Join(app, "index.html"))
		write(t, filepath.Join(app, "index.html"), strings.Replace(html, "<script src=\"evolve.js\"></script>", "", 1))
		write(t, filepath.Join(app, "lib", "x.js"), "protected")
		write(t, filepath.Join(app, "CLAUDE.md"), "no rules")
		return 0, report("Color is blue.", "- Text may be hard to read")
	}
	e.Evolve("make it blue", []string{"TypeError: x"})
	d := r.last("done")
	if d == nil || d["ok"] != true || d["changed"] != true || d["generation"] != 1 {
		t.Fatalf("done = %v", d)
	}
	if d["risks"] != "- Text may be hard to read" {
		t.Fatalf("risks = %v", d["risks"])
	}
	if _, err := os.Stat(filepath.Join(app, "lib")); err == nil {
		t.Fatal("protected path kept")
	}
	if !strings.Contains(read(t, filepath.Join(app, "index.html")), "evolve.js") || !strings.Contains(read(t, filepath.Join(app, "evolve.js")), "HG3EVOLVE_CONFIG") {
		t.Fatal("shell not restored")
	}
	if !strings.Contains(read(t, filepath.Join(app, "CLAUDE.md")), "demo rules") {
		t.Fatal("CLAUDE.md not restored")
	}
	c := e.ReadCard("HEAD")
	if c.Request != "make it blue" || c.Changed != "Color is blue." || c.Base != "1.0" {
		t.Fatalf("card = %+v", c)
	}
	if !strings.Contains(read(t, filepath.Join(app, e.Cfg.History)), "make it blue") {
		t.Fatal("history file")
	}
	if e.dirty() {
		t.Fatal("dirty after evolve")
	}

	// nothing changed -> no generation
	e.RunClaude = func(string) (int, string) { return 0, report("nothing", "none") }
	e.Evolve("look around", nil)
	if d := r.last("done"); d["changed"] != false || e.Generation() != 1 {
		t.Fatalf("no-change evolve: %v", d)
	}
	// Claude Code fails -> back as before
	e.RunClaude = func(p string) (int, string) { replaceIn(e, "12", "99", "")(p); return 1, "" }
	e.Evolve("break", nil)
	if strings.Contains(read(t, filepath.Join(app, "app.js")), "99") || e.Generation() != 1 {
		t.Fatal("failed evolve not discarded")
	}

	u := e.Undo()
	if u["generation"] != 0 || !strings.Contains(read(t, filepath.Join(app, "app.js")), "'black'") {
		t.Fatalf("undo: %v", u)
	}
	if e.Undo()["type"] != "error" {
		t.Fatal("undo below Generation 0")
	}
}

// newVersion writes version 1.1 of the app into a folder.
func newVersion(t *testing.T, appJS string) string {
	d := t.TempDir()
	write(t, filepath.Join(d, "manifest.json"), `{"name":"demo","version":"1.1"}`)
	write(t, filepath.Join(d, "index.html"), "<html>\n<head>\n<title>demo 1.1</title>\n</head>\n<body></body>\n</html>\n")
	write(t, filepath.Join(d, "app.js"), appJS)
	return d
}

// three evolutions on 1.0, then 1.1 arrives: one applies as is, one must be
// redone (conflict), one is already in 1.1.
func evolveThree(t *testing.T, e *Engine) {
	start := e.Generation()
	e.RunClaude = replaceIn(e, "'Hello'", "'Hi'", "none")
	e.Evolve("say hi", nil)
	e.RunClaude = replaceIn(e, "return 12;", "return 14;", "none")
	e.Evolve("bigger", nil)
	e.RunClaude = replaceIn(e, "'black'", "'navy'", "none")
	e.Evolve("navy", nil)
	if e.Generation() != start+3 {
		t.Fatalf("generation %d", e.Generation())
	}
}

var appJS11 = "// app 1.1\n" + filler("x") + "function title() { return 'Hello'; }\n" + filler("y") +
	"function color() { return 'gray'; }\n" + filler("z") + "function size() { return 14; }\n" + filler("v") + filler("w") + "function extra() {}\n"

func checkCarried(t *testing.T, e *Engine, r *rec, results []Result, reapplied *int) {
	t.Helper()
	kinds := []string{}
	for _, x := range results {
		kinds = append(kinds, x.Kind)
	}
	if strings.Join(kinds, ",") != "same,unneeded,redone" {
		t.Fatalf("results %v\n%s", kinds, r.text())
	}
	if *reapplied != 1 {
		t.Fatalf("Claude Code redid %d", *reapplied)
	}
	js := read(t, filepath.Join(e.Cfg.AppDir(), "app.js"))
	if !strings.Contains(js, "'Hi'") || !strings.Contains(js, "'navy'") || !strings.Contains(js, "extra") || !strings.Contains(js, "// app 1.1") {
		t.Fatalf("app.js after carry-over:\n%s", js)
	}
	if e.Generation() != 2 || e.BaseVersion() != "1.1" || e.Version() != "1.1" {
		t.Fatalf("gen %d base %s", e.Generation(), e.BaseVersion())
	}
	if !strings.Contains(read(t, filepath.Join(e.Cfg.AppDir(), "index.html")), "evolve.js") {
		t.Fatal("shell missing in the new Generation 0")
	}
	if e.dirty() {
		t.Fatal("dirty after carry-over: " + e.must("status", "--porcelain"))
	}
	if b := e.must("rev-parse", "--abbrev-ref", "HEAD"); b == "HEAD" {
		t.Fatal("detached HEAD after carry-over")
	}
}

func redoStub(e *Engine, n *int) func(string) (int, string) {
	return func(p string) (int, string) {
		*n++
		if !strings.Contains(p, "navy") || !strings.Contains(p, "1.1") {
			panic("reapply prompt lacks the request or the version:\n" + p[:600])
		}
		replaceIn(e, "'gray'", "'navy'", "")(p)
		return 0, "[Verdict] redone\n" + report("navy again", "none")
	}
}

func TestUpdateFromAndRollback(t *testing.T) {
	e, r, _ := setup(t, "en")
	evolveThree(t, e)
	before := e.must("rev-parse", "HEAD")
	n := 0
	e.RunClaude = redoStub(e, &n)
	results, err := e.UpdateFrom(newVersion(t, appJS11))
	if err != nil {
		t.Fatal(err)
	}
	checkCarried(t, e, r, results, &n)
	if c := e.ReadCard("HEAD"); c.Request != "navy" {
		t.Fatalf("card after redo: %+v", c)
	}

	tag, err := e.RollbackUpdate()
	if err != nil || !strings.HasPrefix(tag, backupTag) {
		t.Fatal(tag, err)
	}
	if e.must("rev-parse", "HEAD") != before || e.Generation() != 3 || e.BaseVersion() != "1.0" {
		t.Fatalf("rollback: gen %d base %s", e.Generation(), e.BaseVersion())
	}
	if _, err := e.RollbackUpdate(); err == nil {
		t.Fatal("second rollback should have nothing to do")
	}
	if _, err := e.UpdateFrom(newVersion(t, appJS11)); err != nil { // can carry over again
		t.Fatal(err)
	}
	if _, err := e.UpdateFrom(newVersion(t, appJS11)); err == nil {
		t.Fatal("same version accepted twice")
	}
}

func TestUpdateOverwrite(t *testing.T) {
	e, r, _ := setup(t, "ja")
	app := e.Cfg.AppDir()
	// an evolution that adds a file: the new version (copied over) does not have it
	e.RunClaude = func(string) (int, string) {
		write(t, filepath.Join(app, "added.js"), "// added\n")
		return 0, "【変えたこと】\nファイル追加\n【起こりうること】\n特になし\n"
	}
	e.Evolve("ファイルを足して", nil)
	evolveThree(t, e)
	if r.last("done")["risks"] != "" {
		t.Fatal("「特になし」 should not be shown as a risk")
	}
	// the user copies 1.1 over the app folder
	if err := copyDir(newVersion(t, appJS11), app, nil); err != nil {
		t.Fatal(err)
	}
	if v := e.PendingUpdate(); v != "1.1" {
		t.Fatalf("pending %q", v)
	}
	// "?" must not throw the new version away
	e.Evolve("something", nil)
	if e.PendingUpdate() != "1.1" {
		t.Fatal("evolve discarded the copied version")
	}
	if u := e.Undo(); u["type"] != "error" {
		t.Fatal("undo while a version waits")
	}
	n := 0
	e.RunClaude = redoStub(e, &n)
	e.Handle(Msg{"cmd": "status"})
	if r.last("status")["pendingUpdate"] != "1.1" {
		t.Fatal("status lacks pendingUpdate")
	}
	e.LongJob(T(e.Lang, "jobUpdate"), e.UpdateOverwrite)
	if d := r.last("done"); d["ok"] != true {
		t.Fatalf("done %v\n%s", d, r.text())
	}
	if e.Generation() != 3 {
		t.Fatalf("generation %d\n%s", e.Generation(), r.text())
	}
	if read(t, filepath.Join(app, "added.js")) != "// added\n" {
		t.Fatal("added file lost")
	}
	if !strings.Contains(r.text(), "そのまま") {
		t.Fatal("Japanese results expected:\n" + r.text())
	}
	if e.PendingUpdate() != "" || e.dirty() {
		t.Fatal("still pending")
	}
}

func TestUpdateCancelRestores(t *testing.T) {
	e, _, _ := setup(t, "en")
	evolveThree(t, e)
	before := e.must("rev-parse", "HEAD")
	e.RunClaude = func(string) (int, string) { e.cancelled.Store(true); return 1, "" }
	e.cancelled.Store(false)
	if _, err := e.UpdateFrom(newVersion(t, appJS11)); err == nil {
		t.Fatal("cancelled carry-over reported success")
	}
	if e.must("rev-parse", "HEAD") != before || e.BaseVersion() != "1.0" || e.dirty() {
		t.Fatal("not restored after cancel")
	}
	if b := e.must("rev-parse", "--abbrev-ref", "HEAD"); b == "HEAD" {
		t.Fatal("detached after cancel")
	}
	if tags := e.must("tag", "--list", backupTag+"*"); tags != "" {
		t.Fatal("backup tag left: " + tags)
	}
}

func TestPacks(t *testing.T) {
	e, _, _ := setup(t, "en")
	if _, _, err := e.ExportPack(filepath.Join(t.TempDir(), "x.json")); err == nil {
		t.Fatal("exported an empty pack")
	}
	evolveThree(t, e)
	file := filepath.Join(t.TempDir(), "pack.json")
	path, n, err := e.ExportPack(file)
	if err != nil || n != 3 || path != file {
		t.Fatal(path, n, err)
	}
	var p pack
	json.Unmarshal([]byte(read(t, file)), &p)
	if p.Format != packFormat || p.Base != "1.0" || p.Items[0].Patch == "" {
		t.Fatalf("pack %+v", p)
	}

	// someone else with the same version loads it
	f, r2, _ := setup(t, "en")
	f.RunClaude = func(string) (int, string) { t.Fatal("should apply mechanically"); return 1, "" }
	results, err := f.ImportPack([]byte(read(t, file)))
	if err != nil || len(results) != 3 {
		t.Fatal(results, err)
	}
	for _, x := range results {
		if x.Kind != "same" {
			t.Fatalf("%+v\n%s", results, r2.text())
		}
	}
	if f.Generation() != 3 || read(t, filepath.Join(f.Cfg.AppDir(), "app.js")) != read(t, filepath.Join(e.Cfg.AppDir(), "app.js")) {
		t.Fatal("imported app differs")
	}
	if c := f.ReadCard("HEAD"); c.Request != "navy" {
		t.Fatalf("imported card %+v", c)
	}
	if _, err := f.ImportPack([]byte(`{"format":"other"}`)); err == nil {
		t.Fatal("accepted a non-pack")
	}
}

func TestLock(t *testing.T) {
	e, r, _ := setup(t, "en")
	if !e.takeLock() {
		t.Fatal("lock")
	}
	e.RunClaude = func(string) (int, string) { t.Fatal("ran while locked"); return 1, "" }
	e.Evolve("x", nil)
	if !strings.Contains(r.text(), T("en", "busy")) {
		t.Fatal("no busy message")
	}
	e.releaseLock()
	// a lock left by a dead process is cleared
	os.WriteFile(e.lockPath(), []byte(`{"host":999999}`), 0o644)
	if e.Running() {
		t.Fatal("stale lock counted as running")
	}
}

func TestParseReport(t *testing.T) {
	r := ParseReport("blah\n【判定】当て直した\n【変えたこと】\nA\n【起こりうること】\n- B\n")
	if r.Verdict != "当て直した" || r.Changed != "A" || r.Risks != "- B" {
		t.Fatalf("%+v", r)
	}
	r = ParseReport("[Verdict] not needed\nalready there")
	if !verdictUnneeded.MatchString(r.Verdict) {
		t.Fatalf("%+v", r)
	}
	if !NoRisk("none") || !NoRisk("特になし") || NoRisk("- data may be lost") {
		t.Fatal("NoRisk")
	}
}

func TestExportApp(t *testing.T) {
	e, _, _ := setup(t, "en")
	evolveThree(t, e)
	file := filepath.Join(t.TempDir(), "app.zip")
	got, err := e.ExportApp(file)
	if err != nil {
		t.Fatal(err)
	}
	list := e.must("-c", "core.quotepath=false", "archive", "--format=tar", "HEAD") // only to make sure git works here
	_ = list
	st, err := os.Stat(got)
	if err != nil || st.Size() == 0 {
		t.Fatal("zip not written")
	}
	raw := read(t, got)
	if !strings.Contains(raw, "Demo/app.js") || strings.Contains(raw, "CLAUDE.md") || strings.Contains(raw, "evolve-history.md") {
		t.Fatal("zip contents wrong")
	}
}

func TestWorlds(t *testing.T) {
	e, r, root := setup(t, "en")
	e.Cfg.Worlds = "worlds"
	app := e.Cfg.AppDir()
	e.RunClaude = replaceIn(e, "'Hello'", "'Hi'", "none")
	e.Evolve("say hi", nil)
	if err := e.SaveWorld("first: one"); err != nil {
		t.Fatal(err)
	}
	if e.CurrentWorld() != "first_ one" {
		t.Fatal("name " + e.CurrentWorld())
	}
	// evolving a named world saves it again
	e.RunClaude = replaceIn(e, "'black'", "'navy'", "none")
	e.Evolve("navy", nil)
	if ws := e.ListWorlds(); len(ws) != 1 || ws[0].Generation != 2 {
		t.Fatalf("%+v", ws)
	}
	if err := e.NewWorld(); err != nil {
		t.Fatal(err)
	}
	if e.Generation() != 0 || e.CurrentWorld() != "" || strings.Contains(read(t, filepath.Join(app, "app.js")), "Hi") {
		t.Fatal("new world is not Generation 0")
	}
	e.Handle(Msg{"cmd": "worldOpen", "name": "first_ one"})
	if d := r.last("done"); d == nil || d["switched"] != true {
		t.Fatalf("%v", d)
	}
	if e.Generation() != 2 || !strings.Contains(read(t, filepath.Join(app, "app.js")), "navy") {
		t.Fatal("world not opened")
	}
	if u := e.Undo(); u["generation"] != 1 {
		t.Fatal(u)
	}
	if ws := e.ListWorlds(); ws[0].Generation != 1 {
		t.Fatal("undo not saved to the world")
	}
	if err := e.DeleteWorld("first_ one"); err != nil {
		t.Fatal(err)
	}
	if len(e.ListWorlds()) != 0 || e.CurrentWorld() != "" {
		t.Fatal("not deleted")
	}
	if _, err := os.Stat(filepath.Join(root, "worlds", "first_ one")); err == nil {
		t.Fatal("folder left")
	}
}
