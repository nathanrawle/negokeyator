package model

import (
	"fmt"
	"strings"
	"time"
	"unicode"
)

const SchemaVersion = 1

type Binding struct {
	LHS       string   `json:"lhs,omitempty"`
	Source    string   `json:"source"`
	Sequence  []string `json:"sequence"`
	Action    string   `json:"action"`
	Mode      string   `json:"mode,omitempty"`
	Scope     string   `json:"scope,omitempty"`
	Buffer    int      `json:"buffer,omitempty"`
	Origin    string   `json:"origin,omitempty"`
	Effect    string   `json:"effect"`
	Output    []string `json:"output,omitempty"`
	Condition string   `json:"condition,omitempty"`
}

type Source struct {
	CurrentBuffer int       `json:"current_buffer,omitempty"`
	Name          string    `json:"name"`
	Status        string    `json:"status"`
	Version       string    `json:"version,omitempty"`
	CollectedAt   time.Time `json:"collected_at"`
	Coverage      string    `json:"coverage"`
	Diagnostics   []string  `json:"diagnostics,omitempty"`
	Bindings      []Binding `json:"bindings"`
}

type Snapshot struct {
	SchemaVersion int       `json:"schema_version"`
	CollectedAt   time.Time `json:"collected_at"`
	Sources       []Source  `json:"sources"`
}

type Context struct {
	Multiplexer string `json:"multiplexer"`
	App         string `json:"app"`
	NvimMode    string `json:"nvim_mode"`
	Buffer      int    `json:"buffer,omitempty"`
	ZshMap      string `json:"zsh_map"`
	AeroMode    string `json:"aero_mode"`
	TmuxTable   string `json:"tmux_table"`
	HerdrMode   string `json:"herdr_mode"`
}

func DefaultContext() Context {
	return Context{Multiplexer: "none", App: "nvim", NvimMode: "n", ZshMap: "main", AeroMode: "main", TmuxTable: "root", HerdrMode: "terminal"}
}

func (c Context) Active(b Binding) bool {
	switch b.Source {
	case "aerospace":
		return b.Mode == "" || b.Mode == c.AeroMode
	case "ghostty", "macos":
		return true
	case "tmux":
		if c.Multiplexer != "tmux" {
			return false
		}
		return b.Mode == "" || b.Mode == "root" || b.Mode == "prefix" || b.Mode == c.TmuxTable || b.Scope == "sequence"
	case "herdr":
		return c.Multiplexer == "herdr" && (b.Mode == "" || b.Mode == "terminal" || b.Mode == c.HerdrMode || b.Scope == "sequence")
	case "nvim":
		return b.Scope != "internal" && (c.Multiplexer != "tmux" || c.TmuxTable == "root") && (c.Multiplexer != "herdr" || c.HerdrMode == "terminal") && c.App == "nvim" && (b.Mode == "" || b.Mode == c.NvimMode || (b.Mode == "v" && (c.NvimMode == "x" || c.NvimMode == "s"))) && (b.Buffer == 0 || b.Buffer == c.Buffer)
	case "zsh":
		return (c.Multiplexer != "tmux" || c.TmuxTable == "root") && (c.Multiplexer != "herdr" || c.HerdrMode == "terminal") && c.App == "zsh" && (b.Mode == "" || b.Mode == c.ZshMap)
	}
	return false
}

func (b Binding) Keys() string { return strings.Join(b.Sequence, " → ") }

var aliases = map[string]string{
	"backslash": "\\", "semicolon": ";", "colon": ":", "comma": ",", "period": ".", "quote": "'", "doublequote": "\"", "ampersand": "&", "minus": "-", "plus": "+", "equal": "=", "backtick": "`", "leftsquarebracket": "[", "rightsquarebracket": "]",
	"return": "enter", "cr": "enter", "esc": "escape", "bs": "backspace", "bspace": "backspace", "btab": "tab", "arrow_left": "left", "arrow_right": "right", "arrow_up": "up", "arrow_down": "down", "ppage": "pageup", "npage": "pagedown", "page_up": "pageup", "page_down": "pagedown", "dc": "delete", "del": "delete", "ins": "insert", "lt": "<",
}

func Normalize(raw string) string {
	if raw == " " {
		return "space"
	}
	if raw == "+" {
		return "+"
	}
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "<") && strings.HasSuffix(raw, ">") {
		raw = raw[1 : len(raw)-1]
	}
	mods := map[string]bool{}
	for {
		changed := false
		for p, m := range map[string]string{"C-": "ctrl", "M-": "alt", "A-": "alt", "S-": "shift", "D-": "cmd"} {
			if strings.HasPrefix(raw, p) {
				mods[m] = true
				raw = raw[len(p):]
				changed = true
				break
			}
		}
		if !changed {
			break
		}
	}
	for {
		i := strings.IndexByte(raw, '+')
		if i < 0 {
			break
		}
		m := strings.ToLower(raw[:i])
		switch m {
		case "control", "ctrl":
			m = "ctrl"
		case "option", "meta", "alt":
			m = "alt"
		case "super", "command", "cmd":
			m = "cmd"
		case "shift":
		default:
			m = ""
		}
		if m == "" {
			break
		}
		mods[m] = true
		raw = raw[i+1:]
	}
	if raw == "BTab" {
		mods["shift"] = true
	}
	rr := []rune(raw)
	if len(rr) == 1 && unicode.IsUpper(rr[0]) && !mods["ctrl"] {
		mods["shift"] = true
	}
	key := strings.ToLower(raw)
	if v, ok := aliases[key]; ok {
		key = v
	}
	if strings.HasPrefix(key, "digit_") {
		key = strings.TrimPrefix(key, "digit_")
	}
	parts := []string{}
	for _, m := range []string{"ctrl", "alt", "shift", "cmd"} {
		if mods[m] {
			parts = append(parts, m)
		}
	}
	if key == "" {
		key = "unknown"
	}
	return strings.Join(append(parts, key), "+")
}

func VimSequence(raw string) []string {
	out := []string{}
	for len(raw) > 0 {
		if raw[0] == '<' {
			if i := strings.IndexByte(raw, '>'); i >= 0 {
				out = append(out, Normalize(raw[:i+1]))
				raw = raw[i+1:]
				continue
			}
		}
		rr := []rune(raw)
		r := rr[0]
		raw = string(rr[1:])
		out = append(out, Normalize(string(r)))
	}
	return out
}

func Pretty(key string) string {
	parts := strings.Split(key, "+")
	for i, p := range parts {
		switch p {
		case "ctrl":
			parts[i] = "Ctrl"
		case "alt":
			parts[i] = "Alt"
		case "cmd":
			parts[i] = "Cmd"
		case "shift":
			parts[i] = "Shift"
		default:
			if len(p) > 1 {
				rr := []rune(p)
				rr[0] = unicode.ToUpper(rr[0])
				parts[i] = string(rr)
			} else {
				parts[i] = strings.ToUpper(p)
			}
		}
	}
	return strings.Join(parts, "+")
}

func (c Context) String() string {
	return fmt.Sprintf("Ghostty / %s / %s (%s)", c.Multiplexer, c.App, map[bool]string{true: c.NvimMode, false: c.ZshMap}[c.App == "nvim"])
}
