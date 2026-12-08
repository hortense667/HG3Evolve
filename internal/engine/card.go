package engine

import (
	"regexp"
	"strings"
)

// Report is what Claude Code says at the end, split into its parts.
type Report struct {
	Verdict string `json:"verdict,omitempty"`
	Changed string `json:"changed,omitempty"`
	Risks   string `json:"risks,omitempty"`
}

// Card is one evolution: the request and what came of it. It is stored as the
// message of the generation's commit, and travels in evolution packs.
type Card struct {
	Subject string `json:"subject"`
	Request string `json:"request"`
	Changed string `json:"changed,omitempty"`
	Risks   string `json:"risks,omitempty"`
	Base    string `json:"base,omitempty"` // version of the app the evolution was made on
	Patch   string `json:"patch,omitempty"`
}

// Labels are accepted in English ([What changed]) and Japanese (【変えたこと】).
var labelRe = regexp.MustCompile(`(?m)(?:【(判定|変えたこと|起こりうること|注文)】|\[(Verdict|What changed|What could go wrong|Request)\])`)

var labelKey = map[string]string{
	"判定": "verdict", "Verdict": "verdict",
	"変えたこと": "changed", "What changed": "changed",
	"起こりうること": "risks", "What could go wrong": "risks",
	"注文": "request", "Request": "request",
}

func sections(text string) map[string]string {
	out := map[string]string{}
	locs := labelRe.FindAllStringSubmatchIndex(text, -1)
	for i, l := range locs {
		var name string
		if l[2] >= 0 {
			name = text[l[2]:l[3]]
		} else {
			name = text[l[4]:l[5]]
		}
		end := len(text)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		key := labelKey[name]
		if _, seen := out[key]; !seen {
			out[key] = strings.TrimSpace(text[l[1]:end])
		}
	}
	return out
}

// ParseReport reads the final report of Claude Code.
func ParseReport(text string) Report {
	text = strings.TrimSpace(text)
	s := sections(text)
	if len(s) == 0 {
		return Report{Changed: text}
	}
	return Report{Verdict: s["verdict"], Changed: s["changed"], Risks: s["risks"]}
}

// NoRisk is true when the risks say there is nothing to worry about.
func NoRisk(r string) bool {
	r = strings.ToLower(strings.Trim(strings.TrimSpace(r), "-・ 。."))
	return r == "" || strings.HasPrefix(r, "特になし") || r == "none" || r == "nothing"
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max])
	}
	return s
}

func (e *Engine) cardMessage(request, kind string, r Report, note string) (string, string) {
	ja := e.Lang == "ja"
	label := func(en, j string) string {
		if ja {
			return "【" + j + "】"
		}
		return "[" + en + "]"
	}
	var b strings.Builder
	b.WriteString("HG3-Base: " + orQ(e.BaseVersion()) + "\nHG3-Kind: " + kind + "\n")
	if note != "" {
		b.WriteString("HG3-Note: " + note + "\n")
	}
	b.WriteString("\n" + label("Request", "注文") + "\n" + strings.TrimSpace(request) + "\n")
	if r.Changed != "" {
		b.WriteString("\n" + label("What changed", "変えたこと") + "\n" + r.Changed + "\n")
	}
	if r.Risks != "" {
		b.WriteString("\n" + label("What could go wrong", "起こりうること") + "\n" + r.Risks + "\n")
	}
	return oneLine(request, 500), b.String()
}

func orQ(s string) string {
	if s == "" {
		return "?"
	}
	return s
}

var baseRe = regexp.MustCompile(`(?m)^HG3-Base: (.*)$`)

// ReadCard reads the card of a generation's commit.
func (e *Engine) ReadCard(commit string) Card {
	msg := e.must("log", "-1", "--format=%B", commit)
	subject := strings.SplitN(msg, "\n", 2)[0]
	s := sections(msg)
	c := Card{Subject: subject, Request: s["request"], Changed: s["changed"], Risks: s["risks"]}
	if c.Request == "" {
		c.Request = subject
	}
	if m := baseRe.FindStringSubmatch(msg); m != nil {
		c.Base = strings.TrimSpace(m[1])
	}
	return c
}

func (e *Engine) commitCard(request, kind string, r Report, note string) {
	e.writeHistory(oneLine(request, 500))
	e.must("add", "-A")
	subject, body := e.cardMessage(request, kind, r, note)
	e.must("commit", "-q", "-m", subject, "-m", body)
}

// patch is the change of a generation, without the history file.
func (e *Engine) patch(commit string) string {
	out, err := e.gitRaw("show", "--format=", "--binary", "--full-index", commit, "--", ".", ":(exclude)"+e.Cfg.History)
	if err != nil {
		panic(err)
	}
	return out
}
