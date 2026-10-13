package collect

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"negokeyator/integrations"
	"negokeyator/internal/model"
)

// Words reads quoted command records without evaluating shell syntax.
func Words(line string) ([]string, error) {
	var out []string
	var current strings.Builder
	quote := rune(0)
	started := false
	rr := []rune(line)
	for i := 0; i < len(rr); i++ {
		r := rr[i]
		if r == '\\' && quote != '\'' {
			if i+1 == len(rr) {
				return nil, fmt.Errorf("trailing escape")
			}
			next := rr[i+1]
			if quote == '"' && next != '"' && next != '\\' && next != '$' && next != '`' {
				current.WriteRune(r)
				started = true
				continue
			}
			i++
			current.WriteRune(next)
			started = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				current.WriteRune(r)
			}
			started = true
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			started = true
			continue
		}
		if unicode.IsSpace(r) {
			if started {
				out = append(out, current.String())
				current.Reset()
				started = false
			}
			continue
		}
		current.WriteRune(r)
		started = true
	}
	if quote != 0 {
		return nil, fmt.Errorf("unclosed quote")
	}
	if started {
		out = append(out, current.String())
	}
	return out, nil
}

func ZshSequence(raw string) []string {
	var chars []byte
	for i := 0; i < len(raw); i++ {
		if raw[i] == '^' && i+1 < len(raw) {
			i++
			if raw[i] == '?' {
				chars = append(chars, 127)
			} else {
				chars = append(chars, raw[i]&31)
			}
			continue
		}
		if raw[i] == '\\' && i+1 < len(raw) {
			i++
			switch raw[i] {
			case 'e', 'E':
				chars = append(chars, 27)
			case 'n':
				chars = append(chars, 10)
			case 'r':
				chars = append(chars, 13)
			case 't':
				chars = append(chars, 9)
			default:
				chars = append(chars, raw[i])
			}
			continue
		}
		chars = append(chars, raw[i])
	}
	known := map[string]string{"\x1b[A": "up", "\x1b[B": "down", "\x1b[C": "right", "\x1b[D": "left", "\x1bOA": "up", "\x1bOB": "down", "\x1bOC": "right", "\x1bOD": "left", "\x1b[Z": "shift+tab", "\x1b[1;3A": "alt+up", "\x1b[1;3B": "alt+down"}
	if key, ok := known[string(chars)]; ok {
		return []string{key}
	}
	var keys []string
	for i := 0; i < len(chars); i++ {
		v := chars[i]
		if v == 27 && i+1 < len(chars) {
			i++
			keys = append(keys, model.Normalize("alt+"+string(chars[i])))
		} else if v < 32 {
			key := model.Normalize("ctrl+" + string(rune(v+96)))
			switch v {
			case 0:
				key = "ctrl+@"
			case 27:
				key = "escape"
			case 28:
				key = "ctrl+\\"
			case 29:
				key = "ctrl+]"
			case 30:
				key = "ctrl+^"
			case 31:
				key = "ctrl+_"
			}
			keys = append(keys, key)
		} else if v == 127 {
			keys = append(keys, "backspace")
		} else {
			keys = append(keys, model.Normalize(string(v)))
		}
	}
	return keys
}
func ParseZsh(raw string) model.Source {
	s := source("zsh")
	s.Status = "saved"
	s.Coverage = "Exported current-shell maps and widget definitions; terminal-byte aliases may be protocol dependent."
	aliases := map[string]string{}
	widgets := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		words, e := Words(line)
		if e != nil || len(words) == 0 {
			continue
		}
		if len(words) >= 4 && words[0] == "bindkey" && words[1] == "-A" {
			aliases[words[3]] = words[2]
		}
		if len(words) >= 3 && words[0] == "zle" && words[1] == "-N" {
			widgets[words[2]] = strings.Join(words[2:], " ")
		}
	}
	for _, line := range strings.Split(raw, "\n") {
		words, e := Words(line)
		if e != nil || len(words) < 4 || words[0] != "bindkey" || !strings.Contains(line, "-M ") {
			continue
		}
		mode := "main"
		macro := false
		rangeBinding := false
		i := 1
		for i < len(words) && strings.HasPrefix(words[i], "-") {
			switch words[i] {
			case "-M":
				i++
				if i < len(words) {
					mode = words[i]
				}
			case "-s":
				macro = true
			case "-R":
				rangeBinding = true
			}
			i++
		}
		if rangeBinding || len(words)-i != 2 {
			continue
		}
		key, action := words[i], words[i+1]
		if action == "undefined-key" {
			continue
		}
		b := actionBinding("zsh", ZshSequence(key), action, "current-shell bindkey export")
		b.Mode = mode
		if macro {
			b.Action = "insert shell text: " + action
		}
		if widget, ok := widgets[action]; ok {
			b.Origin += "; widget " + widget
		}
		s.Bindings = append(s.Bindings, b)
	}
	for alias, target := range aliases {
		for _, b := range append([]model.Binding{}, s.Bindings...) {
			if b.Mode == target {
				b.Mode = alias
				b.Origin += "; alias " + alias + " → " + target
				s.Bindings = append(s.Bindings, b)
			}
		}
	}
	return s
}
func (c *Collector) Zsh(ctx context.Context) model.Source {
	if s, ok := c.saved("zsh"); ok {
		return s
	}
	s := source("zsh")
	s.Coverage = "No configured-shell export available."
	s.Diagnostics = []string{"Run negokeyator-export-zsh in your configured shell after loading the integration."}
	return s
}

func NvimDefaults() []model.Binding {
	var out []model.Binding
	modes := map[string]map[string]string{
		"n": {"<C-f>": "page down", "<C-b>": "page up", "<C-d>": "half page down", "<C-u>": "half page up", "<C-h>": "move left", "<C-j>": "move down", "<C-l>": "redraw screen", "<C-o>": "older jump", "<C-i>": "newer jump", "<C-Left>": "previous WORD", "<C-Right>": "next WORD", "<S-Left>": "previous word", "<S-Right>": "next word", "<S-Up>": "page up", "<S-Down>": "page down", "<C-w><C-l>": "focus right window", "<C-w><C-h>": "focus left window", "<C-w><C-j>": "focus lower window", "<C-w><C-k>": "focus upper window"},
		"i": {"<C-h>": "delete backward", "<C-j>": "insert newline", "<C-k>": "insert digraph", "<C-o>": "one normal command", "<C-q>": "insert literal", "<C-v>": "insert literal", "<C-w>": "delete word", "<C-u>": "delete entered line", "<C-n>": "next completion", "<C-p>": "previous completion", "<C-Left>": "previous word", "<C-Right>": "next word", "<S-Left>": "previous word", "<S-Right>": "next word", "<S-Up>": "page up", "<S-Down>": "page down"},
		"c": {"<C-h>": "delete backward", "<C-j>": "execute command", "<C-k>": "insert digraph", "<C-l>": "complete pattern", "<C-q>": "insert literal", "<C-f>": "command-line window", "<C-r><C-f>": "insert cursor filename", "<S-Up>": "previous history", "<S-Down>": "next history"},
		"t": {"<C-\\><C-n>": "leave terminal mode", "<C-\\><C-o>": "one normal command"},
		"x": {"<C-f>": "page down", "<C-b>": "page up", "<C-h>": "move left", "<C-j>": "move down", "<C-\\><C-n>": "leave visual mode"},
	}
	for mode, keys := range modes {
		for key, action := range keys {
			b := actionBinding("nvim", model.VimSequence(key), action, "documented Neovim native modifier/navigation default")
			b.Mode = mode
			b.Scope = "builtin"
			out = append(out, b)
		}
	}
	for _, mode := range []string{"n", "i", "c"} {
		for _, key := range []string{"<C-\\><C-n>", "<C-\\><C-g>"} {
			b := actionBinding("nvim", model.VimSequence(key), "return to normal mode", "documented Neovim native default")
			b.Mode = mode
			b.Scope = "builtin"
			out = append(out, b)
		}
	}
	return out
}
func ParseNvim(raw []byte) (model.Source, error) {
	var data struct {
		model.Source
		Socket   string `json:"socket"`
		PID      int    `json:"pid"`
		Bindings []struct {
			model.Binding
			LHS string `json:"lhs"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return model.Source{}, err
	}
	s := data.Source
	s.Bindings = nil
	for _, item := range data.Bindings {
		b := item.Binding
		if len(b.Sequence) == 0 {
			b.Sequence = model.VimSequence(item.LHS)
		}
		if len(b.Sequence) > 0 {
			s.Bindings = append(s.Bindings, b)
		}
	}
	for _, native := range NvimDefaults() {
		present := false
		for _, existing := range s.Bindings {
			if existing.Scope == "builtin" && existing.Mode == native.Mode && existing.Keys() == native.Keys() {
				present = true
				break
			}
		}
		if !present {
			s.Bindings = append(s.Bindings, native)
		}
	}
	return s, nil
}
func (c *Collector) Nvim(ctx context.Context) model.Source {
	s := source("nvim")
	s.Status = "partial"
	s.Coverage = "Native modifier/navigation defaults only; runtime mappings require a socket or export."
	s.Bindings = NvimDefaults()
	socket := c.Config.NvimSocket
	if socket == "" {
		data, err := os.ReadFile(filepath.Join(c.Config.StateDir, "nvim.json"))
		if err == nil {
			var snapshot struct {
				Sources []struct {
					Socket string `json:"socket"`
				} `json:"sources"`
			}
			if json.Unmarshal(data, &snapshot) == nil && len(snapshot.Sources) > 0 {
				socket = snapshot.Sources[0].Socket
			}
		}
	}
	if socket != "" {
		if info, err := os.Stat(socket); err == nil && info.Mode()&os.ModeSocket != 0 {
			lua := "(function() local module = (function()\n" + integrations.Neovim + "\nend)(); return module.collect() end)()"
			expression := "json_encode(luaeval(" + strconv.Quote(lua) + "))"
			raw, e := c.Run(ctx, "nvim", "-u", "NONE", "-i", "NONE", "--headless", "--server", socket, "--remote-expr", expression)
			if e == nil {
				parsed, e := ParseNvim([]byte(strings.TrimSpace(raw)))
				if e == nil {
					return parsed
				}
				diagnostic(&s, e)
			} else {
				diagnostic(&s, e)
			}
		} else {
			s.Diagnostics = append(s.Diagnostics, "Neovim socket is unavailable: "+socket)
		}
	}
	if saved, ok := c.saved("nvim"); ok {
		// Export helpers carry unnormalized lhs strings so saved data uses the same parser.
		data, err := json.Marshal(saved)
		if err == nil {
			parsed, e := ParseNvim(data)
			if e == nil && len(parsed.Bindings) > len(NvimDefaults()) {
				return parsed
			}
		}
		for _, p := range append(c.Config.Snapshots, filepath.Join(c.Config.StateDir, "nvim.json")) {
			raw, e := os.ReadFile(p)
			if e != nil {
				continue
			}
			var snap struct {
				SchemaVersion int               `json:"schema_version"`
				Sources       []json.RawMessage `json:"sources"`
			}
			if json.Unmarshal(raw, &snap) != nil || snap.SchemaVersion != 1 {
				continue
			}
			for _, item := range snap.Sources {
				parsed, e := ParseNvim(item)
				if e == nil && parsed.Name == "nvim" {
					parsed.Status = "saved"
					parsed.Diagnostics = append(parsed.Diagnostics, "Saved export; unloaded plugins and later mapping changes are not represented.")
					return parsed
				}
			}
		}
	}
	s.Diagnostics = append(s.Diagnostics, "Select --nvim-socket or export from a configured editor.")
	return s
}
