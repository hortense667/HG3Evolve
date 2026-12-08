// hg3evolve: the "?" button for any app. Press "?", say what you want, and
// Claude Code changes the app; each change is a generation you can undo, carry
// over to a new version of the app, or share as an evolution pack.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/hortense667/hg3evolve/internal/engine"
)

const usage = `hg3evolve %s — the "?" button for any app

Usage: hg3evolve <command> [-c evolve.json] [options]

  init [folder]          write evolve.json and EVOLVE.md to start with
  serve                  serve the app at http://127.0.0.1:<port>/ with the "?" (web apps)
  install-native -extension <id>[,<id>...]
                         register the engine for a Chrome extension (Native Messaging)
  status                 generation, version, and a new version waiting to be carried over
  history                the generations so far
  evolve "<request>"     evolve once from the command line
  undo                   go back one generation
  update [folder]        carry the evolutions over to a new version (folder with the new
                         version; without it, the version copied over the app folder)
  rollback-update        undo the latest carry-over
  export [file]          write the evolutions to an evolution pack (default: Downloads)
  import <file>          apply an evolution pack
  share [file]           save the app as it is now as a zip, to hand to others
  guard                  put the "?" and the rules back into the app now
  shell [file]           write the "?" script for an extension (what "shell" in evolve.json copies)

-c is evolve.json or its folder (default: the current folder).
Chrome starts hg3evolve by itself for extensions; you do not run "native" yourself.
`

const version = "0.2.0"

func main() {
	args := os.Args[1:]
	// Chrome starts a Native Messaging host with the extension's origin as an argument
	for _, a := range args {
		if strings.HasPrefix(a, "chrome-extension://") {
			if err := runNative(a); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		}
	}
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Printf(usage, version)
		return
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Println(version)
		return
	}
	cmd := args[0]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	cfgPath := fs.String("c", ".", "evolve.json or its folder")
	lang := fs.String("lang", "", "language of messages: en or ja")
	ext := fs.String("extension", "", "Chrome extension ID(s), comma separated (install-native)")
	open := fs.Bool("open", false, "open the browser (serve)")
	fs.Parse(args[1:])
	rest := fs.Args()

	if cmd == "init" {
		dir := "."
		if len(rest) > 0 {
			dir = rest[0]
		}
		fail(initFolder(dir, *lang))
		return
	}

	cfg, err := engine.LoadConfig(*cfgPath)
	fail(err)
	if *lang == "ja" || *lang == "en" {
		cfg.Language, cfg.ShellLang = *lang, *lang
	}
	switch cmd {
	case "serve":
		fail(serve(cfg, *open))
	case "install-native":
		fail(installNative(cfg, *cfgPath, *ext))
	case "native":
		fail(fmt.Errorf("Chrome starts this by itself; run \"hg3evolve install-native\" to register it"))
	case "shell": // needs no repository: for putting the "?" into an app before it is distributed
		raw := (&engine.Engine{Cfg: cfg}).ShellScript("native")
		if len(rest) == 0 {
			os.Stdout.Write(raw)
		} else {
			fail(os.WriteFile(rest[0], raw, 0o644))
		}
	default:
		os.Exit(runCLI(cfg, cmd, rest))
	}
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "hg3evolve:", err)
		os.Exit(1)
	}
}

// ---------- command line ----------

// console prints what the engine says, the way the "?" would show it.
type console struct {
	mu sync.Mutex
	ok bool
}

func (c *console) send(m engine.Msg) {
	c.mu.Lock()
	defer c.mu.Unlock()
	text, _ := m["text"].(string)
	switch m["type"] {
	case "log":
		fmt.Println(text)
	case "error":
		c.ok = false
		fmt.Fprintln(os.Stderr, "✖ "+text)
	case "status":
		if r, _ := m["request"].(string); r != "" {
			fmt.Println("▶ " + r)
		}
	case "done":
		c.ok, _ = m["ok"].(bool)
		if e, _ := m["error"].(string); e != "" {
			fmt.Fprintln(os.Stderr, "✖ "+e)
		}
		if r, _ := m["risks"].(string); r != "" {
			fmt.Println("⚠ " + r)
		}
		if g, ok := m["generation"]; ok {
			fmt.Printf("generation %v\n", g)
		}
	}
}

func runCLI(cfg *engine.Config, cmd string, rest []string) int {
	out := &console{ok: true}
	e, err := engine.New(cfg, out.send)
	fail(err)
	arg := ""
	if len(rest) > 0 {
		arg = rest[0]
	}
	switch cmd {
	case "status":
		fmt.Printf("%s\ngeneration %d\n", cfg.DisplayName(e.Lang), e.Generation())
		if v := e.Version(); v != "" {
			fmt.Println("version " + v)
		}
		if v := e.PendingUpdate(); v != "" {
			fmt.Printf("version %s was copied over the app: run \"hg3evolve update\" to carry the evolutions over\n", v)
		}
		if e.Running() {
			fmt.Println("evolving now")
		}
	case "history":
		for i, l := range e.HistoryLines() {
			fmt.Printf("%3d  %s\n", i, l)
		}
	case "guard":
		e.Guard()
	case "evolve":
		if strings.TrimSpace(arg) == "" {
			fail(fmt.Errorf("evolve needs a request"))
		}
		e.Evolve(strings.Join(rest, " "), nil)
	case "undo":
		out.send(e.Undo())
	case "update":
		if arg == "" {
			if e.PendingUpdate() == "" {
				fail(fmt.Errorf("%s", engine.T(e.Lang, "noPending")))
			}
			e.LongJob(engine.T(e.Lang, "jobUpdate"), e.UpdateOverwrite)
		} else {
			e.LongJob(engine.T(e.Lang, "jobUpdate"), func() error { _, err := e.UpdateFrom(arg); return err })
		}
	case "rollback-update":
		tag, err := e.RollbackUpdate()
		fail(err)
		fmt.Println(engine.T(e.Lang, "rolledBack", tag))
	case "export":
		path, n, err := e.ExportPack(arg)
		fail(err)
		fmt.Println(engine.T(e.Lang, "exported", n, path))
	case "share":
		path, err := e.ExportApp(arg)
		fail(err)
		fmt.Println(engine.T(e.Lang, "sharedApp", path))
	case "import":
		raw, err := os.ReadFile(arg)
		fail(err)
		e.LongJob(engine.T(e.Lang, "jobImport"), func() error { _, err := e.ImportPack(raw); return err })
	default:
		fmt.Fprintf(os.Stderr, "hg3evolve: unknown command %q\n\n", cmd)
		fmt.Fprintf(os.Stderr, usage, version)
		return 2
	}
	if !out.ok {
		return 1
	}
	return 0
}

// ---------- init ----------

func initFolder(dir, lang string) error {
	if lang != "ja" {
		lang = "en"
	}
	abs, _ := filepath.Abs(dir)
	os.MkdirAll(abs, 0o755)
	cfgPath := filepath.Join(abs, "evolve.json")
	if _, err := os.Stat(cfgPath); err == nil {
		return fmt.Errorf("%s already exists", cfgPath)
	}
	name := filepath.Base(abs)
	cfg := fmt.Sprintf(`{
  "name": %q,
  "app": "app",
  "template": "template",
  "language": %q,
  "serve": { "port": 3939, "index": "index.html" }
}
`, name, lang)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		return err
	}
	rules := filepath.Join(abs, "EVOLVE.md")
	if _, err := os.Stat(rules); os.IsNotExist(err) {
		text := "# About this app\n\n(Tell Claude Code what this app is, how it is built, and what must not change.)\n"
		if lang == "ja" {
			text = "# このアプリについて\n\n（このアプリが何か、どう作られているか、変えてはいけないことを Claude Code に伝える）\n"
		}
		os.WriteFile(rules, []byte(text), 0o644)
	}
	tpl := filepath.Join(abs, "template")
	if _, err := os.Stat(tpl); os.IsNotExist(err) {
		os.MkdirAll(tpl, 0o755)
		os.WriteFile(filepath.Join(tpl, "index.html"), []byte("<!DOCTYPE html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n<title>"+name+
			"</title>\n</head>\n<body>\n<h1>"+name+"</h1>\n<p>Press ? at the bottom right.</p>\n</body>\n</html>\n"), 0o644)
	}
	fmt.Printf("wrote %s, EVOLVE.md and template/\nnext: hg3evolve serve -c %s -open\n", cfgPath, dir)
	fmt.Println("(Claude Code must be installed and signed in.)")
	if runtime.GOOS != "windows" {
		fmt.Println("(Git must be installed.)")
	}
	return nil
}
