package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hortense667/hg3evolve/internal/engine"
)

const shellTag = `<script src="/__hg3evolve/evolve.js"></script>`

// hub sends what the engine says to every open page (Server-Sent Events).
type hub struct {
	mu      sync.Mutex
	clients map[chan []byte]bool
}

func (h *hub) send(m engine.Msg) {
	raw, _ := json.Marshal(m)
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c <- raw:
		default: // a page that does not read: drop rather than block the engine
		}
	}
}

// serve: the app folder at http://127.0.0.1:port/, every HTML page with the "?".
func serve(cfg *engine.Config, openBrowser bool) error {
	h := &hub{clients: map[chan []byte]bool{}}
	e, err := engine.New(cfg, h.send)
	if err != nil {
		return err
	}
	e.Guard()
	port := strconv.Itoa(cfg.Serve.Port)
	allowedHosts := map[string]bool{"127.0.0.1:" + port: true, "localhost:" + port: true}
	shellJS := func() []byte { return e.ShellScript("http") }

	mux := http.NewServeMux()
	mux.HandleFunc("/__hg3evolve/evolve.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(shellJS())
	})
	mux.HandleFunc("/__hg3evolve/events", func(w http.ResponseWriter, r *http.Request) {
		fl, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "no streaming", 500)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		c := make(chan []byte, 256)
		h.mu.Lock()
		h.clients[c] = true
		h.mu.Unlock()
		defer func() { h.mu.Lock(); delete(h.clients, c); h.mu.Unlock() }()
		fmt.Fprint(w, ": hello\n\n")
		fl.Flush()
		tick := time.NewTicker(25 * time.Second)
		defer tick.Stop()
		for {
			select {
			case raw := <-c:
				fmt.Fprintf(w, "data: %s\n\n", raw)
				fl.Flush()
			case <-tick.C:
				fmt.Fprint(w, ": ping\n\n")
				fl.Flush()
			case <-r.Context().Done():
				return
			}
		}
	})
	mux.HandleFunc("/__hg3evolve/cmd", func(w http.ResponseWriter, r *http.Request) {
		// the custom header cannot be sent by another site's page without CORS permission
		if r.Method != http.MethodPost || r.Header.Get("X-HG3-Evolve") != "1" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var m engine.Msg
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<20)).Decode(&m); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		go e.Handle(m) // answers go out through the events
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		serveApp(w, r, cfg)
	})

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// only this machine, and only by these names (stops DNS rebinding)
		if !allowedHosts[r.Host] {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		return err
	}
	url := "http://127.0.0.1:" + port + "/"
	fmt.Printf("%s: %s  (generation %d)\nCtrl+C to stop.\n", cfg.DisplayName(cfg.Language), url, e.Generation())
	if openBrowser {
		go openURL(url)
	}
	return http.Serve(ln, handler)
}

func serveApp(w http.ResponseWriter, r *http.Request, cfg *engine.Config) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p := path.Clean("/" + r.URL.Path)
	for _, part := range strings.Split(p, "/") {
		if part == ".git" || strings.HasPrefix(part, ".") && part != "" {
			http.NotFound(w, r)
			return
		}
	}
	root := cfg.AppDir()
	file := filepath.Join(root, filepath.FromSlash(p))
	st, err := os.Stat(file)
	if err == nil && st.IsDir() {
		if !strings.HasSuffix(r.URL.Path, "/") {
			http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
			return
		}
		file = filepath.Join(file, cfg.Serve.Index)
		st, err = os.Stat(file)
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store") // a reload after an evolution must see the new files
	ext := strings.ToLower(filepath.Ext(file))
	if ext == ".html" || ext == ".htm" {
		raw, err := os.ReadFile(file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(injectShell(raw))
		return
	}
	f, err := os.Open(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	if t := mime.TypeByExtension(ext); t != "" {
		w.Header().Set("Content-Type", t)
	}
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// injectShell puts the "?" script first in <head>, so it also catches the page's own errors.
func injectShell(html []byte) []byte {
	if bytes.Contains(html, []byte("/__hg3evolve/evolve.js")) {
		return html
	}
	lower := bytes.ToLower(html)
	if i := bytes.Index(lower, []byte("<head")); i >= 0 {
		if j := bytes.IndexByte(html[i:], '>'); j >= 0 {
			at := i + j + 1
			return append(append(append([]byte{}, html[:at]...), []byte(shellTag)...), html[at:]...)
		}
	}
	return append([]byte(shellTag), html...)
}

func openURL(url string) {
	switch runtime.GOOS {
	case "windows":
		exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		exec.Command("open", url).Start()
	default:
		exec.Command("xdg-open", url).Start()
	}
}
