package collect

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"negokeyator/internal/model"
)

func ParseMacOS(raw []byte, origin string) ([]model.Binding, error) {
	var document struct {
		Keys map[string]struct {
			Enabled bool `json:"enabled"`
			Value   struct {
				Parameters []int `json:"parameters"`
			} `json:"value"`
		} `json:"AppleSymbolicHotKeys"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, err
	}
	names := map[string]string{"32": "Mission Control", "33": "Application windows", "79": "Move left a Space", "80": "Move left a Space (shift companion)", "81": "Move right a Space", "82": "Move right a Space (shift companion)", "60": "Previous input source", "61": "Next input source", "64": "Spotlight", "65": "Finder search", "118": "Switch application windows", "119": "Switch application windows"}
	special := map[int]string{123: "left", 124: "right", 125: "down", 126: "up", 48: "tab", 49: "space", 36: "enter", 53: "escape", 51: "backspace", 115: "home", 119: "end", 116: "pageup", 121: "pagedown"}
	var out []model.Binding
	for id, item := range document.Keys {
		if !item.Enabled || len(item.Value.Parameters) != 3 {
			continue
		}
		p := item.Value.Parameters
		key := special[p[1]]
		condition := ""
		if key == "" {
			if p[0] >= 32 && p[0] < 65535 {
				key = string(rune(p[0]))
			} else {
				key = fmt.Sprintf("keycode%d", p[1])
				condition = "physical keycode requires keyboard-layout verification"
			}
		}
		mods := []string{}
		for _, m := range []struct {
			mask int
			name string
		}{{262144, "ctrl"}, {524288, "alt"}, {131072, "shift"}, {1048576, "cmd"}} {
			if p[2]&m.mask != 0 {
				mods = append(mods, m.name)
			}
		}
		b := actionBinding("macos", []string{model.Normalize(strings.Join(append(mods, key), "+"))}, names[id], fmt.Sprintf("%s symbolic hotkey %s, keycode %d", origin, id, p[1]))
		if b.Action == "" {
			b.Action = "macOS shortcut " + id
		}
		// Companion shortcuts can depend on their disabled parent preference.
		if id == "80" || id == "82" {
			condition = "shift companion; parent shortcut and system state may affect activation"
		}
		if condition != "" {
			b.Effect = "conditional"
			b.Condition = condition
		}
		out = append(out, b)
	}
	return out, nil
}
func (c *Collector) MacOS(ctx context.Context) model.Source {
	s := source("macos")
	s.Coverage = "Explicit enabled symbolic shortcuts; missing system defaults and application-menu shortcuts are not enumerated."
	if runtime.GOOS != "darwin" {
		s.Diagnostics = []string{"macOS shortcuts are unavailable on this platform."}
		return s
	}
	home, _ := os.UserHomeDir()
	path := filepath.Join(home, "Library/Preferences/com.apple.symbolichotkeys.plist")
	raw, err := c.Run(ctx, "/usr/bin/plutil", "-convert", "json", "-o", "-", path)
	if err != nil {
		diagnostic(&s, err)
		return c.unavailable(s)
	}
	s.Bindings, err = ParseMacOS([]byte(raw), path)
	diagnostic(&s, err)
	if err == nil {
		s.Status = "configured"
	}
	return s
}
