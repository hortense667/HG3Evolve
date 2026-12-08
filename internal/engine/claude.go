package engine

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// claudePath: evolve.json "claude", then PATH. For the npm package, the real
// claude.exe is used directly (no console window, and Stop works reliably).
func (e *Engine) claudePath() string {
	if e.Cfg.Claude != "" {
		return e.Cfg.Claude
	}
	p, err := exec.LookPath("claude")
	if err != nil {
		return "claude"
	}
	exe := filepath.Join(filepath.Dir(p), "node_modules", "@anthropic-ai", "claude-code", "bin", "claude.exe")
	if _, err := os.Stat(exe); err == nil {
		return exe
	}
	return p
}

func describeTool(name string, input map[string]any) string {
	target := ""
	if f, ok := input["file_path"].(string); ok {
		target = filepath.Base(f)
	} else if s, ok := input["pattern"].(string); ok {
		target = s
	} else if s, ok := input["path"].(string); ok {
		target = s
	}
	return strings.TrimSpace("🔧 " + name + " " + target)
}

// runClaude runs `claude -p` in the app folder, streaming its work to the "?".
// Claude Code may only read and write files there. Returns (exit code, final report).
func (e *Engine) runClaude(prompt string) (int, string) {
	cmd := exec.Command(e.claudePath(), "-p", "--output-format", "stream-json", "--verbose",
		"--permission-mode", "acceptEdits", "--allowedTools", "Read,Edit,Write,Glob,Grep")
	cmd.Dir = e.Cfg.AppDir()
	startGroup(cmd)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		e.log(err.Error(), "error")
		return 1, ""
	}
	e.mu.Lock()
	e.claudePID = cmd.Process.Pid
	e.mu.Unlock()
	e.setLockClaude(cmd.Process.Pid)
	io.WriteString(stdin, prompt)
	stdin.Close()

	errLines := make(chan []string, 1)
	go func() {
		raw, _ := io.ReadAll(stderr)
		errLines <- strings.Split(strings.TrimSpace(string(raw)), "\n")
	}()

	final := ""
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1024*1024), 64*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev struct {
			Type    string `json:"type"`
			Message struct {
				Content []struct {
					Type  string         `json:"type"`
					Text  string         `json:"text"`
					Name  string         `json:"name"`
					Input map[string]any `json:"input"`
				} `json:"content"`
			} `json:"message"`
			Result     string   `json:"result"`
			DurationMS float64  `json:"duration_ms"`
			Cost       *float64 `json:"total_cost_usd"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "assistant":
			for _, c := range ev.Message.Content {
				if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
					final = strings.TrimSpace(c.Text)
					t := final
					if r := []rune(t); len(r) > 4000 {
						t = string(r[:4000])
					}
					e.log(t, "")
				} else if c.Type == "tool_use" {
					e.log(describeTool(c.Name, c.Input), "tool")
				}
			}
		case "result":
			if ev.Result != "" {
				final = strings.TrimSpace(ev.Result)
			}
			text := T(e.Lang, "seconds", int(ev.DurationMS/1000+0.5))
			if ev.Cost != nil {
				c := strings.TrimRight(strings.TrimRight(ftoa(*ev.Cost), "0"), ".")
				if c == "" {
					c = "0"
				}
				text += " / $" + c
			}
			e.log(text, "tool")
		}
	}
	err := cmd.Wait()
	e.mu.Lock()
	e.claudePID = 0
	e.mu.Unlock()
	code := 0
	if err != nil {
		code = 1
		if x, ok := err.(*exec.ExitError); ok && x.ExitCode() > 0 {
			code = x.ExitCode()
		}
		lines := <-errLines
		if len(lines) > 5 {
			lines = lines[len(lines)-5:]
		}
		for _, l := range lines {
			if strings.TrimSpace(l) != "" {
				e.log(l, "error")
			}
		}
	}
	return code, final
}

func ftoa(f float64) string {
	b, _ := json.Marshal(float64(int(f*1000+0.5)) / 1000)
	return string(b)
}
