package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hortense667/hg3evolve/internal/engine"
)

// Where hg3evolve keeps which extension evolves which app.
func configDir() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "HG3Evolve")
}

// targets: extension origin (chrome-extension://ID/) -> evolve.json
func loadTargets() map[string]string {
	t := map[string]string{}
	if raw, err := os.ReadFile(filepath.Join(configDir(), "targets.json")); err == nil {
		json.Unmarshal(raw, &t)
	}
	return t
}

func saveTargets(t map[string]string) error {
	os.MkdirAll(configDir(), 0o755)
	raw, _ := json.MarshalIndent(t, "", "  ")
	return os.WriteFile(filepath.Join(configDir(), "targets.json"), raw, 0o644)
}

func origin(id string) string { return "chrome-extension://" + strings.Trim(id, "/ ") + "/" }

// installNative registers hg3evolve as the Native Messaging host for the extension(s).
func installNative(cfg *engine.Config, cfgPath, ids string) error {
	if cfg.Native.Name == "" {
		return errors.New(`evolve.json needs "native": {"name": "com.example.myapp_evolve"}`)
	}
	if ids == "" {
		return errors.New("give the extension ID with -extension (chrome://extensions, Developer mode)")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	abs, _ := filepath.Abs(filepath.Join(cfg.Dir, "evolve.json"))
	t := loadTargets()
	for _, id := range strings.Split(ids, ",") {
		if strings.TrimSpace(id) != "" {
			t[origin(id)] = abs
		}
	}
	if err := saveTargets(t); err != nil {
		return err
	}
	// every extension registered for this host name may talk to it
	origins := []string{}
	for o, p := range t {
		if c, err := engine.LoadConfig(p); err == nil && c.Native.Name == cfg.Native.Name {
			origins = append(origins, o)
		}
	}
	sort.Strings(origins)
	manifest, _ := json.MarshalIndent(map[string]any{
		"name": cfg.Native.Name, "description": "HG3 Evolve: " + cfg.Name,
		"path": exe, "type": "stdio", "allowed_origins": origins,
	}, "", "  ")

	switch runtime.GOOS {
	case "windows":
		dir := filepath.Join(configDir(), "hosts")
		os.MkdirAll(dir, 0o755)
		file := filepath.Join(dir, cfg.Native.Name+".json")
		if err := os.WriteFile(file, manifest, 0o644); err != nil {
			return err
		}
		for _, key := range []string{`HKCU\Software\Google\Chrome\NativeMessagingHosts\`, `HKCU\Software\Microsoft\Edge\NativeMessagingHosts\`} {
			if out, err := exec.Command("reg", "add", key+cfg.Native.Name, "/ve", "/t", "REG_SZ", "/d", file, "/f").CombinedOutput(); err != nil {
				return fmt.Errorf("reg add: %v %s", err, out)
			}
		}
		fmt.Println("registered", file)
	default:
		home, _ := os.UserHomeDir()
		dirs := []string{
			filepath.Join(home, ".config", "google-chrome", "NativeMessagingHosts"),
			filepath.Join(home, ".config", "chromium", "NativeMessagingHosts"),
		}
		if runtime.GOOS == "darwin" {
			dirs = []string{
				filepath.Join(home, "Library", "Application Support", "Google", "Chrome", "NativeMessagingHosts"),
				filepath.Join(home, "Library", "Application Support", "Microsoft Edge", "NativeMessagingHosts"),
			}
		}
		for _, d := range dirs {
			os.MkdirAll(d, 0o755)
			file := filepath.Join(d, cfg.Native.Name+".json")
			if err := os.WriteFile(file, manifest, 0o644); err != nil {
				return err
			}
			fmt.Println("registered", file)
		}
	}
	// make Generation 0 now, so the first "?" is quick
	if _, err := engine.New(cfg, func(engine.Msg) {}); err != nil {
		return err
	}
	fmt.Printf("%s -> %s\nReload the extension; a small \"?\" peeks out at the right edge of its page.\n", strings.Join(origins, ", "), abs)
	return nil
}

// runNative talks to the "?" in an extension over Native Messaging
// (each message: 4-byte length, little endian, then JSON).
func runNative(from string) error {
	var mu sync.Mutex
	gone := false
	send := func(m engine.Msg) {
		raw, _ := json.Marshal(m)
		mu.Lock()
		defer mu.Unlock()
		if gone {
			return
		}
		var n [4]byte
		binary.LittleEndian.PutUint32(n[:], uint32(len(raw)))
		if _, err := os.Stdout.Write(append(n[:], raw...)); err != nil {
			gone = true
		}
	}
	p, ok := loadTargets()[from]
	if !ok {
		send(engine.Msg{"type": "error", "text": "hg3evolve: this extension is not registered (" + from + "). Run hg3evolve install-native."})
		return nil
	}
	cfg, err := engine.LoadConfig(p)
	if err != nil {
		send(engine.Msg{"type": "error", "text": err.Error()})
		return nil
	}
	e, err := engine.New(cfg, send)
	if err != nil {
		send(engine.Msg{"type": "error", "text": err.Error()})
		return nil
	}
	for {
		var n [4]byte
		if _, err := io.ReadFull(os.Stdin, n[:]); err != nil {
			break
		}
		size := binary.LittleEndian.Uint32(n[:])
		if size > 64<<20 {
			break
		}
		buf := make([]byte, size)
		if _, err := io.ReadFull(os.Stdin, buf); err != nil {
			break
		}
		var m engine.Msg
		if json.Unmarshal(buf, &m) != nil {
			continue
		}
		e.Handle(m)
	}
	// the page went away (often: the reload after an evolution). Finish what is running.
	mu.Lock()
	gone = true
	mu.Unlock()
	time.Sleep(200 * time.Millisecond)
	for e.HoldsLock() {
		time.Sleep(300 * time.Millisecond)
	}
	return nil
}
