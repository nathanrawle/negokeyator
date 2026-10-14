package probe

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"negokeyator/internal/model"
)

type Event struct {
	At       time.Time `json:"at"`
	Hex      string    `json:"hex"`
	Key      string    `json:"key"`
	Aliases  []string  `json:"aliases,omitempty"`
	Protocol string    `json:"protocol"`
	Type     string    `json:"type,omitempty"`
}

func modifiers(key string, n int) string {
	bits := n - 1
	var mods []string
	for _, m := range []struct {
		bit  int
		name string
	}{{4, "ctrl"}, {2, "alt"}, {1, "shift"}, {8, "cmd"}, {16, "hyper"}, {32, "meta"}} {
		if bits&m.bit != 0 {
			mods = append(mods, m.name)
		}
	}
	return model.Normalize(strings.Join(append(mods, key), "+"))
}
func kittyKey(code int) string {
	if k, ok := map[int]string{27: "escape", 13: "enter", 9: "tab", 127: "backspace", 57348: "insert", 57349: "delete", 57350: "left", 57351: "right", 57352: "up", 57353: "down", 57354: "pageup", 57355: "pagedown", 57356: "home", 57357: "end"}[code]; ok {
		return k
	}
	if code >= 57364 && code <= 57398 {
		return fmt.Sprintf("f%d", code-57363)
	}
	if code < 32 || code > 0x10ffff {
		return fmt.Sprintf("codepoint%d", code)
	}
	return string(rune(code))
}
func frame(raw []byte) (key, protocol, eventType string, aliases []string) {
	s := string(raw)
	protocol = "legacy"
	if strings.HasPrefix(s, "\x1b[") && strings.HasSuffix(s, "u") {
		fields := strings.Split(s[2:len(s)-1], ";")
		code, _ := strconv.Atoi(strings.Split(fields[0], ":")[0])
		mod := 1
		eventType = "press"
		if len(fields) > 1 {
			values := strings.Split(fields[1], ":")
			mod, _ = strconv.Atoi(values[0])
			if len(values) > 1 {
				eventType = map[string]string{"1": "press", "2": "repeat", "3": "release"}[values[1]]
			}
		}
		return modifiers(kittyKey(code), mod), "CSI-u / Kitty", eventType, nil
	}
	arrows := map[byte]string{'A': "up", 'B': "down", 'C': "right", 'D': "left", 'H': "home", 'F': "end", 'Z': "tab"}
	if strings.HasPrefix(s, "\x1b[") && len(s) >= 3 {
		end := s[len(s)-1]
		body := s[2 : len(s)-1]
		mod := 1
		fields := strings.Split(body, ";")
		if len(fields) > 1 {
			mod, _ = strconv.Atoi(fields[1])
		}
		if k, ok := arrows[end]; ok {
			if end == 'Z' {
				mod = 2
			}
			return modifiers(k, mod), "CSI", "press", nil
		}
		if end == '~' {
			code, _ := strconv.Atoi(fields[0])
			if k, ok := map[int]string{1: "home", 2: "insert", 3: "delete", 4: "end", 5: "pageup", 6: "pagedown", 11: "f1", 12: "f2", 13: "f3", 14: "f4", 15: "f5", 17: "f6", 18: "f7", 19: "f8", 20: "f9", 21: "f10", 23: "f11", 24: "f12"}[code]; ok {
				return modifiers(k, mod), "CSI", "press", nil
			}
		}
		return "unknown", "terminal sequence", "", nil
	}
	if strings.HasPrefix(s, "\x1bO") && len(s) == 3 {
		if k, ok := arrows[s[2]]; ok {
			return k, "SS3", "press", nil
		}
		if s[2] >= 'P' && s[2] <= 'S' {
			return fmt.Sprintf("f%d", s[2]-'P'+1), "SS3", "press", nil
		}
	}
	if len(raw) == 1 {
		v := raw[0]
		if v == 27 {
			return "escape", protocol, "press", []string{"escape", "ctrl+["}
		}
		if v == 127 {
			return "backspace", protocol, "press", nil
		}
		if v < 32 {
			key = model.Normalize("ctrl+" + string(rune(v+96)))
			switch v {
			case 0:
				key = "ctrl+@"
				aliases = []string{"ctrl+@", "ctrl+space"}
			case 9:
				aliases = []string{"tab", "ctrl+i"}
			case 10:
				aliases = []string{"ctrl+j", "linefeed"}
			case 13:
				aliases = []string{"enter", "ctrl+m"}
			case 28:
				key = "ctrl+\\"
			case 29:
				key = "ctrl+]"
			case 30:
				key = "ctrl+^"
			case 31:
				key = "ctrl+_"
			}
			return key, protocol, "press", aliases
		}
	}
	if len(raw) > 1 && raw[0] == 27 {
		key, _, _, aliases = frame(raw[1:])
		return model.Normalize("alt+" + key), protocol, "press", aliases
	}
	if utf8.Valid(raw) {
		return model.Normalize(s), "UTF-8", "press", nil
	}
	return "unknown", "incomplete UTF-8", "", nil
}
func Decode(raw []byte) []Event {
	var out []Event
	for len(raw) > 0 {
		n := 1
		if raw[0] == 27 && len(raw) > 1 {
			if raw[1] == '[' {
				n = len(raw)
				for i := 2; i < len(raw); i++ {
					if raw[i] >= 0x40 && raw[i] <= 0x7e {
						n = i + 1
						break
					}
				}
			} else if raw[1] == 'O' {
				n = min(3, len(raw))
			} else {
				_, size := utf8.DecodeRune(raw[1:])
				n = 1 + size
			}
		} else if raw[0] >= 32 {
			_, n = utf8.DecodeRune(raw)
		}
		key, protocol, typ, aliases := frame(raw[:n])
		out = append(out, Event{At: time.Now().UTC(), Hex: hex.EncodeToString(raw[:n]), Key: key, Protocol: protocol, Type: typ, Aliases: aliases})
		raw = raw[n:]
	}
	return out
}
