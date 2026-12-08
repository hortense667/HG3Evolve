package engine

import (
	"encoding/json"

	"github.com/hortense667/hg3evolve/shell"
)

// ShellScript is the "?" script with its settings in front.
// transport is "http" (served by hg3evolve serve) or "native" (Chrome extension).
func (e *Engine) ShellScript(transport string) []byte {
	cfg, _ := json.Marshal(map[string]string{
		"transport": transport, "native": e.Cfg.Native.Name,
		"name": e.Cfg.Name, "nameJa": e.Cfg.NameJa, "lang": e.Cfg.ShellLang,
		"button": e.Cfg.Button, "side": e.Cfg.Side, "worlds": boolStr(e.Cfg.Worlds != ""),
		"langSwitch": boolStr(e.Cfg.LanguageSwitch),
	})
	return append([]byte("self.HG3EVOLVE_CONFIG = "+string(cfg)+";\n"), shell.Script...)
}

func boolStr(b bool) string {
	if b {
		return "1"
	}
	return ""
}
