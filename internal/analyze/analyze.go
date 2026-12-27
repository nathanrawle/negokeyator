package analyze

import (
	"fmt"
	"slices"
	"strings"

	"negokeyator/internal/model"
)

type Finding struct {
	Status string   `json:"status"`
	Steps  []string `json:"steps"`
}

func layer(source string) int {
	switch source {
	case "macos", "aerospace":
		return 0
	case "ghostty":
		return 1
	case "tmux", "herdr":
		return 2
	case "nvim", "zsh":
		return 3
	}
	return 4
}

// CoverageAffects reports whether bindings missing from source could change target's finding.
// Sources sharing a layer count because their relative precedence is unknown.
func CoverageAffects(source, target string) bool { return layer(source) <= layer(target) }

// Upstream reports whether source handles input strictly before target.
func Upstream(source, target string) bool { return layer(source) < layer(target) }

func prefix(a, b []string) bool { return len(a) <= len(b) && slices.Equal(a, b[:len(a)]) }

func encodingAlias(a, b string) bool {
	for _, pair := range [][2]string{{"ctrl+i", "tab"}, {"ctrl+m", "enter"}, {"ctrl+h", "backspace"}, {"ctrl+[", "escape"}, {"ctrl+@", "ctrl+space"}} {
		if (a == pair[0] && b == pair[1]) || (a == pair[1] && b == pair[0]) {
			return true
		}
	}
	return false
}

func Evaluate(target model.Binding, bindings []model.Binding, c model.Context) Finding {
	f := Finding{Status: "available"}
	if !c.Active(target) {
		return Finding{Status: "inactive", Steps: []string{"This binding's application, mode, or buffer is inactive in the selected context."}}
	}
	keys := slices.Clone(target.Sequence)
	uncertain := false
	transformed := false
	for stage := 0; stage <= layer(target.Source); stage++ {
		for event := range keys {
			candidates := []model.Binding{}
			for _, b := range bindings {
				if !c.Active(b) || layer(b.Source) != stage || b.Effect == "prefix" {
					continue
				}
				if b.Source == target.Source && b.Scope == "sequence" && len(b.Sequence) > 1 && !prefix(b.Sequence, keys) {
					continue
				}
				match := prefix(b.Sequence, keys[:event+1]) && len(b.Sequence) == event+1
				if len(b.Sequence) == 1 && stage < layer(target.Source) {
					match = b.Sequence[0] == keys[event]
				}
				if !match && len(b.Sequence) == 1 && stage < layer(target.Source) && encodingAlias(b.Sequence[0], keys[event]) {
					match = true
					b.Effect = "conditional"
					b.Condition = "legacy byte alias for " + keys[event] + "; current encoding is unverified"
				}
				if match {
					candidates = append(candidates, b)
				}
			}
			if stage == layer(target.Source) {
				// A local map overrides a global default rather than competing with it.
				for _, b := range candidates {
					if b.Source == target.Source && b.Mode == target.Mode && slices.Equal(b.Sequence, target.Sequence) && ((b.Buffer != 0 && target.Buffer == 0) || (target.Scope == "builtin" && b.Scope != "builtin")) {
						return Finding{Status: "captured", Steps: append(f.Steps, fmt.Sprintf("%s runtime map overrides this binding (buffer %d): %s", b.Source, b.Buffer, b.Action))}
					}
				}
				for _, b := range candidates {
					if b.Source == target.Source && b.Mode == target.Mode &&
						b.Buffer == target.Buffer && b.Scope == target.Scope &&
						b.Scope != "builtin" && slices.Equal(b.Sequence, target.Sequence) &&
						b.Action != target.Action {
						return Finding{Status: "conditional/uncertain", Steps: append(f.Steps,
							"Multiple active actions claim this shortcut in "+target.Source+
								"; dispatch priority is unverified: "+b.Action)}
					}
				}
				if stage != 0 {
					continue
				}
			}
			if len(candidates) == 0 {
				continue
			}
			if len(candidates) > 1 {
				owners := map[string]bool{}
				for _, b := range candidates {
					owners[b.Source] = true
				}
				if len(owners) > 1 {
					uncertain = true
					f.Steps = append(f.Steps, "macOS and AeroSpace both claim this event; global precedence is not established.")
					continue
				}
			}
			for _, b := range candidates {
				if b.Source == target.Source {
					continue
				}
				detail := fmt.Sprintf("%s: %s → %s", b.Source, model.Pretty(keys[event]), b.Action)
				switch b.Effect {
				case "pass":
					f.Steps = append(f.Steps, detail+" (forwarded)")
				case "transform":
					f.Steps = append(f.Steps, detail+" (transformed to "+strings.Join(b.Output, " → ")+")")
					if len(b.Output) == 1 {
						keys[event] = b.Output[0]
					} else {
						uncertain = true
					}
					transformed = true
				case "conditional":
					uncertain = true
					f.Steps = append(f.Steps, detail+" (conditional: "+b.Condition+")")
				default:
					if uncertain {
						f.Status = "conditional/uncertain"
					} else if transformed {
						f.Status = "transformed"
					} else {
						f.Status = "captured"
					}
					f.Steps = append(f.Steps, detail+" (captures input before "+target.Source+")")
					return f
				}
			}
		}
	}
	if c.Multiplexer != "none" && layer(target.Source) > 2 {
		for _, b := range bindings {
			if b.Source == c.Multiplexer && b.Effect == "prefix" && len(b.Sequence) > 0 && slices.Contains(keys, b.Sequence[0]) {
				f.Steps = append(f.Steps, c.Multiplexer+" reserves the initial key as its prefix.")
				if uncertain {
					f.Status = "conditional/uncertain"
				} else {
					f.Status = "captured"
				}
				return f
			}
		}
	}
	if transformed {
		f.Status = "transformed"
	} else if uncertain {
		f.Status = "conditional/uncertain"
	}
	f.Steps = append(f.Steps, fmt.Sprintf("%s: %s → %s", target.Source, target.Keys(), target.Action))
	if target.Condition != "" {
		f.Steps = append(f.Steps, "Binding condition: "+target.Condition)
		if f.Status == "available" {
			f.Status = "conditional/uncertain"
		}
	}
	return f
}

func Flatten(s model.Snapshot) []model.Binding {
	var all []model.Binding
	for _, source := range s.Sources {
		all = append(all, source.Bindings...)
	}
	return all
}
