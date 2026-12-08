package engine

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// gitPath finds git: evolve.json "git", then a git folder next to hg3evolve
// (a bundled MinGit on Windows), then PATH.
func (e *Engine) gitPath() (string, error) {
	if e.Cfg.Git != "" {
		return e.Cfg.Git, nil
	}
	if exe, err := os.Executable(); err == nil {
		for _, p := range []string{
			filepath.Join(filepath.Dir(exe), "git", "cmd", "git.exe"),
			filepath.Join(filepath.Dir(exe), "git", "bin", "git"),
		} {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p, nil
			}
		}
	}
	p, err := exec.LookPath("git")
	if err != nil {
		return "", errors.New(T(e.Lang, "gitMissing"))
	}
	return p, nil
}

// git runs git in the app folder and returns stdout without surrounding space.
func (e *Engine) git(args ...string) (string, error) {
	out, err := e.gitRaw(args...)
	return strings.TrimSpace(out), err
}

// gitRaw keeps stdout exactly (patches need their trailing CRs).
func (e *Engine) gitRaw(args ...string) (string, error) {
	exe, err := e.gitPath()
	if err != nil {
		return "", err
	}
	full := append([]string{"-c", "user.name=HG3 evolve", "-c", "user.email=evolve@localhost",
		"-c", "core.autocrlf=false", "-c", "core.quotepath=false"}, args...)
	cmd := exec.Command(exe, full...)
	cmd.Dir = e.Cfg.AppDir()
	hideWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// must is git that panics on failure; Handle recovers and reports it.
func (e *Engine) must(args ...string) string {
	out, err := e.git(args...)
	if err != nil {
		panic(err)
	}
	return out
}

func (e *Engine) ok(args ...string) bool {
	_, err := e.git(args...)
	return err == nil
}

// ---------- generations ----------

// base is the commit of Generation 0 of the current version (git config
// hg3.base; for repositories made before that, the first commit).
func (e *Engine) base() string {
	if b, _ := e.git("config", "--get", "hg3.base"); b != "" && e.ok("cat-file", "-e", b+"^{commit}") {
		return b
	}
	roots := strings.Split(e.must("rev-list", "--max-parents=0", "HEAD"), "\n")
	return roots[len(roots)-1]
}

func (e *Engine) Generation() int {
	n, _ := strconv.Atoi(e.must("rev-list", "--count", e.base()+"..HEAD"))
	return n
}

func (e *Engine) dirty() bool { return e.must("status", "--porcelain") != "" }

func (e *Engine) discard() {
	e.must("reset", "-q", "--hard", "HEAD")
	e.must("clean", "-q", "-fd")
}

func (e *Engine) changedBetween(a, b string) []string {
	out := e.must("diff", "--name-only", a, b)
	if out == "" {
		return []string{}
	}
	return strings.Split(out, "\n")
}

func (e *Engine) fullReload(files []string) bool {
	for _, f := range files {
		for _, r := range e.Cfg.FullReload {
			if f == r {
				return true
			}
		}
	}
	return false
}

// HistoryLines: the heading of Generation 0, then the request of each generation.
func (e *Engine) HistoryLines() []string {
	b := e.base()
	lines := []string{e.must("log", "-1", "--format=%s", b)}
	if rest := e.must("log", "--format=%s", "--reverse", b+"..HEAD"); rest != "" {
		lines = append(lines, strings.Split(rest, "\n")...)
	}
	return lines
}

// ensureRepo makes Generation 0 when the app folder is not yet recorded.
func (e *Engine) ensureRepo() error {
	dir := e.Cfg.AppDir()
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		if e.Cfg.Template == "" {
			return fmt.Errorf("app folder not found: %s", dir)
		}
		if err := copyDir(e.Cfg.path(e.Cfg.Template), dir, nil); err != nil {
			return err
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return nil
	}
	if _, err := e.git("init", "-q"); err != nil {
		return err
	}
	e.must("config", "core.autocrlf", "false")
	gi := filepath.Join(dir, ".gitignore")
	if _, err := os.Stat(gi); os.IsNotExist(err) {
		os.WriteFile(gi, []byte("__pycache__/\n*.pyc\n.DS_Store\nThumbs.db\nnode_modules/\n"), 0o644)
	}
	e.must("add", "-A")
	e.must("commit", "-q", "--allow-empty", "-m", "original")
	e.guard(true)
	e.writeHistory("")
	e.must("add", "-A")
	e.must("commit", "-q", "--amend", "-m", T(e.Lang, "gen0", e.Cfg.DisplayName(e.Lang), e.Version()))
	return nil
}
