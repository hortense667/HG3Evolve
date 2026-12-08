// Package engine is the part of HG3 Evolve that does not depend on how the
// "?" talks to it: it runs Claude Code in the app folder, records each change
// as a generation (git commit = evolution card), undoes, carries evolutions
// over to a new version of the app, and exports / imports evolution packs.
package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Inject keeps one piece of text in a file of the app (for example the
// <script> tag that loads the "?"). The guard puts it back if Claude removes it.
type Inject struct {
	File string `json:"file"`
	Text string `json:"text"`
	// Where: "first-line" puts Text on the first line; otherwise Text goes
	// right after the first of After that is found, or at the very top.
	Where string   `json:"where,omitempty"`
	After []string `json:"after,omitempty"`
}

// Config is evolve.json. Paths are relative to the folder of evolve.json.
type Config struct {
	Name     string `json:"name"`               // shown on the name tag
	NameJa   string `json:"nameJa,omitempty"`   // name tag in Japanese (optional)
	App      string `json:"app"`                // folder that evolves
	Template string `json:"template,omitempty"` // copied to App when App does not exist yet
	Version  string `json:"version,omitempty"`  // JSON file in App whose "version" is the app version (e.g. manifest.json)
	Rules    string `json:"rules,omitempty"`    // app-specific rules for Claude (default EVOLVE.md)
	History  string `json:"history,omitempty"`  // history file written into App (default evolve-history.md)
	Language string `json:"language,omitempty"` // default language of messages: "en" or "ja"
	// LanguageSwitch keeps the English/日本語 switch in the "?" panel even when
	// Language is set: Language is then only the language the app starts in.
	LanguageSwitch bool `json:"languageSwitch,omitempty"`

	// Shell is the file name of the "?" script copied into App (needed when
	// the app cannot load it from the engine, e.g. a Chrome extension).
	Shell   string   `json:"shell,omitempty"`
	Protect []string `json:"protect,omitempty"` // paths in App that evolutions may not change
	Inject  []Inject `json:"inject,omitempty"`
	// FullReload lists files whose change needs more than a page reload
	// (e.g. manifest.json of an extension). Sent to the "?" with each result.
	FullReload []string `json:"fullReload,omitempty"`
	// Preset adds checks for a kind of app. "chrome-extension": keeps
	// Permissions in manifest.json, restores files the manifest points to,
	// and removes files starting with "_".
	Preset      string   `json:"preset,omitempty"`
	Permissions []string `json:"permissions,omitempty"`

	// Button: how the "?" waits on the page. "tab" (default): only a sliver at
	// the edge of the window until the pointer comes; "button": always shown;
	// "hidden": not shown until Ctrl+Shift+? or HG3Evolve.open() from the app.
	Button string `json:"button,omitempty"`
	// Worlds is a folder for named copies of the app ("Save as" / "Open" / "New"
	// in the "?" panel). Leave it out to have no worlds.
	Worlds string `json:"worlds,omitempty"`
	Side   string `json:"side,omitempty"` // "right" (default) or "left"

	Native struct {
		Name string `json:"name,omitempty"` // Native Messaging host name, e.g. jp.example.myapp_evolve
	} `json:"native,omitempty"`
	Serve struct {
		Port  int    `json:"port,omitempty"`  // default 3939
		Index string `json:"index,omitempty"` // default index.html
	} `json:"serve,omitempty"`

	Claude string `json:"claude,omitempty"` // path to claude (default: found on PATH)
	Git    string `json:"git,omitempty"`    // path to git (default: next to hg3evolve, then PATH)

	Dir string `json:"-"` // folder of evolve.json
	// ShellLang is the language the "?" shows: Language if evolve.json sets it,
	// otherwise "" (the browser's language).
	ShellLang string `json:"-"`
}

// LoadConfig reads evolve.json (path may be the file or its folder).
func LoadConfig(path string) (*Config, error) {
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		path = filepath.Join(path, "evolve.json")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", path, err)
	}
	c := &Config{}
	if err := json.Unmarshal(raw, c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	abs, _ := filepath.Abs(path)
	c.Dir = filepath.Dir(abs)
	if c.App == "" {
		return nil, errors.New("evolve.json: \"app\" (the folder that evolves) is required")
	}
	if c.Name == "" {
		c.Name = filepath.Base(c.AppDir())
	}
	if c.History == "" {
		c.History = "evolve-history.md"
	}
	if c.Rules == "" {
		c.Rules = "EVOLVE.md"
	}
	if c.Language == "ja" || c.Language == "en" {
		c.ShellLang = c.Language
	}
	if c.Language != "ja" {
		c.Language = "en"
	}
	if c.Serve.Port == 0 {
		c.Serve.Port = 3939
	}
	if c.Serve.Index == "" {
		c.Serve.Index = "index.html"
	}
	return c, nil
}

func (c *Config) path(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(c.Dir, p)
}

// AppDir is the absolute folder that evolves.
func (c *Config) AppDir() string { return c.path(c.App) }

// DisplayName returns the name tag text for a language.
func (c *Config) DisplayName(lang string) string {
	if lang == "ja" && c.NameJa != "" {
		return c.NameJa
	}
	return c.Name
}
