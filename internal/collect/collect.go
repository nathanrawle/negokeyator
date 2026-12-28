package collect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pelletier/go-toml/v2"
	"negokeyator/internal/model"
)

type Runner func(context.Context, string, ...string) (string, error)
type Collector struct {
	Config Config
	Run    Runner
}

// Not embedded: a promoted ReadFrom would let io.Copy skip the limit in Write.
type cappedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.max {
		return 0, errors.New("command output exceeds limit")
	}
	return b.buf.Write(p)
}
func (b *cappedBuffer) String() string { return b.buf.String() }
func Run(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var out, stderr cappedBuffer
	out.max = 8 << 20
	stderr.max = 64 << 10
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return out.String(), nil
}
func New(c Config) *Collector { return &Collector{c, Run} }
func source(name string) model.Source {
	return model.Source{Name: name, Status: "unavailable", CollectedAt: time.Now().UTC(), Bindings: []model.Binding{}}
}
func diagnostic(s *model.Source, err error) {
	if err != nil {
		s.Diagnostics = append(s.Diagnostics, err.Error())
	}
}
func actionBinding(source string, keys []string, action, origin string) model.Binding {
	return model.Binding{Source: source, Sequence: keys, Action: action, Origin: origin, Effect: "capture"}
}
func stringsOf(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, v := range x {
			out = append(out, stringsOf(v)...)
		}
		return out
	case []string:
		return x
	}
	return nil
}
func sortedKeys(m map[string]any) []string {
	return slices.Sorted(maps.Keys(m))
}

func (c *Collector) Collect(ctx context.Context) model.Snapshot {
	funcs := []func(context.Context) model.Source{c.AeroSpace, c.Ghostty, c.Tmux, c.Herdr, c.Nvim, c.Zsh, c.MacOS}
	result := model.Snapshot{SchemaVersion: model.SchemaVersion, CollectedAt: time.Now().UTC(), Sources: make([]model.Source, len(funcs))}
	var wg sync.WaitGroup
	for i, f := range funcs {
		wg.Add(1)
		go func(i int, f func(context.Context) model.Source) { defer wg.Done(); result.Sources[i] = f(ctx) }(i, f)
	}
	wg.Wait()
	for i := range result.Sources {
		sort.SliceStable(result.Sources[i].Bindings, func(a, b int) bool {
			x, y := result.Sources[i].Bindings[a], result.Sources[i].Bindings[b]
			if x.Keys() != y.Keys() {
				return x.Keys() < y.Keys()
			}
			if x.Mode != y.Mode {
				return x.Mode < y.Mode
			}
			if x.Buffer != y.Buffer {
				return x.Buffer < y.Buffer
			}
			return x.Scope < y.Scope
		})
	}
	return result
}

const savedNotice = "Saved export; runtime changes since collection are not reflected."

// Incomplete statuses outrank the saved label so imports cannot hide coverage gaps.
func savedStatus(status string) string {
	if status == "unavailable" || status == "partial" {
		return status
	}
	return "saved"
}

// MarkSaved labels a source read from a snapshot without hiding incomplete coverage.
func MarkSaved(s model.Source) model.Source {
	s.Status = savedStatus(s.Status)
	if !slices.Contains(s.Diagnostics, savedNotice) {
		s.Diagnostics = append(s.Diagnostics, savedNotice)
	}
	return s
}
func (c *Collector) saved(name string) (model.Source, bool) {
	files := append([]string{}, c.Config.Snapshots...)
	files = append(files, filepath.Join(c.Config.StateDir, name+".json"))
	var newest model.Source
	found := false
	for _, p := range files {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var snap model.Snapshot
		if json.Unmarshal(data, &snap) == nil && snap.SchemaVersion == model.SchemaVersion {
			for _, s := range snap.Sources {
				if s.Name == name && (!found || s.CollectedAt.After(newest.CollectedAt)) {
					newest = s
					found = true
				}
			}
		}
	}
	if found {
		newest = MarkSaved(newest)
	}
	return newest, found
}
func (c *Collector) unavailable(s model.Source) model.Source {
	if saved, ok := c.saved(s.Name); ok {
		saved.Diagnostics = append(saved.Diagnostics, s.Diagnostics...)
		return saved
	}
	return s
}

func ParseAeroSpace(data []byte, origin string) ([]model.Binding, error) {
	var modes map[string]any
	if err := json.Unmarshal(data, &modes); err != nil {
		return nil, err
	}
	return aeroBindings(modes, origin), nil
}
func aeroBindings(modes map[string]any, origin string) []model.Binding {
	var out []model.Binding
	for _, mode := range sortedKeys(modes) {
		m, ok := modes[mode].(map[string]any)
		if !ok {
			continue
		}
		bindings, _ := m["binding"].(map[string]any)
		for _, key := range sortedKeys(bindings) {
			b := actionBinding("aerospace", []string{model.Normalize(strings.ReplaceAll(key, "-", "+"))}, strings.Join(stringsOf(bindings[key]), "; "), origin)
			b.Mode = mode
			out = append(out, b)
		}
	}
	return out
}
func (c *Collector) AeroSpace(ctx context.Context) model.Source {
	s := source("aerospace")
	s.Coverage = "Configured modes; app-specific/global precedence is not measured."
	data, err := c.Run(ctx, "aerospace", "config", "--get", "mode", "--json")
	if err == nil {
		s.Bindings, err = ParseAeroSpace([]byte(data), "aerospace loaded config")
		if err == nil {
			s.Status = "live"
			return s
		}
	}
	diagnostic(&s, err)
	raw, readErr := os.ReadFile(c.Config.AeroSpace)
	if readErr == nil {
		var config map[string]any
		if readErr = toml.Unmarshal(raw, &config); readErr == nil {
			modes, _ := config["mode"].(map[string]any)
			s.Bindings = aeroBindings(modes, c.Config.AeroSpace)
			s.Status = "configured"
		}
	}
	diagnostic(&s, readErr)
	if s.Status == "unavailable" {
		return c.unavailable(s)
	}
	return s
}

func ParseTmux(raw string, prefixes []string) []model.Binding {
	var out []model.Binding
	for _, p := range prefixes {
		if p != "" && p != "None" {
			b := actionBinding("tmux", []string{model.Normalize(p)}, "enter prefix table", "tmux effective prefix")
			b.Effect = "prefix"
			out = append(out, b)
		}
	}
	for _, line := range strings.Split(raw, "\n") {
		parts := strings.SplitN(line, "\t", 5)
		if len(parts) < 5 {
			continue
		}
		table, key, cmd, note := parts[0], parts[1], parts[2], parts[4]
		b := actionBinding("tmux", []string{model.Normalize(key)}, cmd, "tmux live key table "+table)
		if note != "" {
			b.Action = note + ": " + cmd
		}
		b.Mode = table
		trimmed := strings.TrimSpace(cmd)
		if strings.HasPrefix(trimmed, "if-shell") || strings.HasPrefix(trimmed, "if ") {
			b.Effect = "conditional"
			b.Condition = "tmux conditional command; not executed by this viewer"
		} else if strings.HasPrefix(trimmed, "send-keys ") || trimmed == "send-prefix" {
			words, _ := Words(trimmed)
			if len(words) == 2 && words[0] == "send-keys" && model.Normalize(words[1]) == model.Normalize(key) {
				b.Effect = "pass"
			} else {
				b.Effect = "conditional"
				b.Condition = "forwarded keys or targets require runtime command interpretation"
			}
		}
		if table == "prefix" {
			for _, p := range prefixes {
				if p != "" && p != "None" {
					copy := b
					copy.Sequence = []string{model.Normalize(p), model.Normalize(key)}
					copy.Scope = "sequence"
					out = append(out, copy)
				}
			}
		} else {
			out = append(out, b)
		}
	}
	return out
}
func (c *Collector) Tmux(ctx context.Context) model.Source {
	s := source("tmux")
	s.Coverage = "Live key tables and session prefixes; shell/format conditions remain conditional."
	data, err := c.Run(ctx, "tmux", "-N", "list-keys", "-F", "#{key_table}\t#{key_string}\t#{key_command}\t#{key_repeat}\t#{key_note}")
	if err != nil {
		diagnostic(&s, err)
		return c.unavailable(s)
	}
	args := []string{"-N", "show-options", "-qv"}
	if c.Config.TmuxTarget != "" {
		args = append(args, "-t", c.Config.TmuxTarget)
	} else {
		args = append(args, "-g")
	}
	var prefixes []string
	for _, name := range []string{"prefix", "prefix2"} {
		value, e := c.Run(ctx, "tmux", append(append([]string{}, args...), name)...)
		diagnostic(&s, e)
		prefixes = append(prefixes, strings.TrimSpace(value))
	}
	s.Bindings = ParseTmux(data, prefixes)
	s.Status = "live"
	v, _ := c.Run(ctx, "tmux", "-V")
	s.Version = strings.TrimSpace(v)
	return s
}

var defaultKey = regexp.MustCompile(`^# ([a-z_]+) = (.*)$`)

func HerdrDefaults(raw string) map[string]any {
	lines := []string{}
	inKeys := false
	for _, line := range strings.Split(raw, "\n") {
		if line == "[keys]" {
			inKeys = true
			continue
		}
		if inKeys && line == "[server]" {
			break
		}
		if inKeys {
			if m := defaultKey.FindStringSubmatch(line); m != nil {
				if m[1] == "key" || m[1] == "type" || m[1] == "command" || m[1] == "width" || m[1] == "height" {
					continue
				}
				lines = append(lines, m[1]+" = "+m[2])
			}
		}
	}
	var values map[string]any
	_ = toml.Unmarshal([]byte(strings.Join(lines, "\n")), &values)
	if values == nil {
		values = map[string]any{}
	}
	if _, ok := values["copy_mode"]; !ok {
		values["copy_mode"] = "prefix+["
	}
	for name, key := range map[string]string{"swap_pane_left": "prefix+shift+h", "swap_pane_down": "prefix+shift+j", "swap_pane_up": "prefix+shift+k", "swap_pane_right": "prefix+shift+l"} {
		if _, ok := values[name]; !ok {
			values[name] = key
		}
	}
	return values
}
func ParseHerdr(raw []byte, defaults map[string]any, origin string) ([]model.Binding, error) {
	var cfg map[string]any
	if err := toml.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	keys, _ := cfg["keys"].(map[string]any)
	merged := map[string]any{}
	for k, v := range defaults {
		merged[k] = v
	}
	for k, v := range keys {
		merged[k] = v
	}
	prefixes := stringsOf(merged["prefix"])
	if len(prefixes) == 0 {
		prefixes = []string{"ctrl+b"}
	}
	var out []model.Binding
	for _, p := range prefixes {
		b := actionBinding("herdr", []string{model.Normalize(p)}, "enter prefix mode", origin)
		b.Effect = "prefix"
		out = append(out, b)
	}
	add := func(name string, value any) {
		for _, key := range stringsOf(value) {
			if key == "" {
				continue
			}
			expanded := []string{key}
			if strings.HasSuffix(key, "1..9") {
				expanded = nil
				for i := 1; i <= 9; i++ {
					expanded = append(expanded, strings.TrimSuffix(key, "1..9")+fmt.Sprint(i))
				}
			}
			for _, key := range expanded {
				sequences := [][]string{{model.Normalize(key)}}
				scope := ""
				mode := "terminal"
				if strings.HasPrefix(key, "prefix+") {
					sequences = nil
					scope = "sequence"
					mode = "prefix"
					for _, p := range prefixes {
						sequences = append(sequences, []string{model.Normalize(p), model.Normalize(strings.TrimPrefix(key, "prefix+"))})
					}
				}
				if strings.HasPrefix(name, "navigate_") {
					mode = "navigate"
				}
				for _, seq := range sequences {
					b := actionBinding("herdr", seq, strings.ReplaceAll(name, "_", " "), origin+" [keys]."+name)
					b.Scope = scope
					b.Mode = mode
					out = append(out, b)
				}
			}
		}
	}
	for _, name := range sortedKeys(merged) {
		if name == "prefix" || name == "command" || name == "indexed" {
			continue
		}
		add(name, merged[name])
	}
	if commands, ok := keys["command"].([]any); ok {
		for _, item := range commands {
			if command, ok := item.(map[string]any); ok {
				name, ok := command["description"].(string)
				if !ok {
					name = fmt.Sprint(command["command"])
				}
				add(name, command["key"])
			}
		}
	}
	if indexed, ok := keys["indexed"].(map[string]any); ok {
		for name, value := range indexed {
			if modifier, ok := value.(string); ok && modifier != "" {
				add("indexed "+name, modifier+"+1..9")
			}
		}
	}
	return out, nil
}
func (c *Collector) Herdr(ctx context.Context) model.Source {
	s := source("herdr")
	s.Coverage = "Configured keys plus installed defaults; current client reload state is unverified."
	raw, err := os.ReadFile(c.Config.Herdr)
	if err != nil && !os.IsNotExist(err) {
		diagnostic(&s, err)
		return c.unavailable(s)
	}
	defaults, e := c.Run(ctx, "herdr", "--default-config")
	diagnostic(&s, e)
	if err != nil && e != nil {
		diagnostic(&s, err)
		return c.unavailable(s)
	}
	values := HerdrDefaults(defaults)
	if e != nil {
		s.Coverage = "Custom config only; default coverage is incomplete."
	}
	s.Bindings, err = ParseHerdr(raw, values, c.Config.Herdr)
	if err != nil {
		diagnostic(&s, err)
		return c.unavailable(s)
	}
	s.Status = "configured"
	v, _ := c.Run(ctx, "herdr", "--version")
	s.Version = strings.TrimSpace(v)
	return s
}

func ParseGhostty(raw, origin string) []model.Binding {
	var out []model.Binding
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "keybind") {
			continue
		}
		_, rhs, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, action, ok := strings.Cut(strings.TrimSpace(rhs), "=")
		if !ok {
			continue
		}
		action = strings.TrimSpace(action)
		key = strings.TrimSpace(key)
		flags := []string{}
		for strings.Contains(key, ":") {
			f, rest, _ := strings.Cut(key, ":")
			flags = append(flags, f)
			key = rest
		}
		seq := []string{}
		for _, k := range strings.Split(key, ">") {
			seq = append(seq, model.Normalize(k))
		}
		b := actionBinding("ghostty", seq, action, origin)
		if action == "unbound" {
			b.Effect = "pass"
		}
		if strings.HasPrefix(action, "esc:") {
			text := strings.TrimPrefix(action, "esc:")
			if len([]rune(text)) == 1 {
				b.Effect = "transform"
				b.Output = []string{model.Normalize("alt+" + text)}
			}
		} else if strings.HasPrefix(action, "text:") {
			b.Effect = "conditional"
			b.Condition = "writes configured bytes; inspect in the raw tester"
		}
		if strings.HasPrefix(action, "adjust_selection:") || action == "end_search" || strings.Contains(action, "navigate_search") {
			b.Effect = "conditional"
			b.Condition = "terminal selection or search state"
		}
		for _, f := range flags {
			switch f {
			case "unconsumed":
				b.Effect = "pass"
			case "performable":
				b.Effect = "conditional"
				b.Condition = "terminal action must be performable"
			case "global":
				b.Scope = "global"
			case "all":
				b.Condition = "all terminal surfaces"
			default:
				b.Effect = "conditional"
				b.Condition = "unrecognized flag " + f
			}
		}
		out = append(out, b)
	}
	return out
}

// ghosttyConfig returns the config text with includes expanded. Missing required includes are
// returned separately, so a not-exist error always refers to path itself.
func ghosttyConfig(path string, seen map[string]bool) (string, []error, error) {
	path = Expand(path)
	if seen[path] {
		return "", nil, fmt.Errorf("Ghostty include cycle: %s", path)
	}
	if len(seen) > 32 {
		return "", nil, errors.New("too many Ghostty includes")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", nil, err
	}
	seen[path] = true
	lines := []string{}
	var missing []error
	for _, line := range strings.Split(string(raw), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(key) == "config-file" {
			p := strings.TrimSpace(value)
			optional := strings.HasPrefix(p, "?")
			p = strings.TrimPrefix(p, "?")
			p = Expand(p)
			if !filepath.IsAbs(p) {
				p = filepath.Join(filepath.Dir(path), p)
			}
			extra, nested, e := ghosttyConfig(p, seen)
			missing = append(missing, nested...)
			if os.IsNotExist(e) && !optional {
				missing = append(missing, fmt.Errorf("Ghostty required include in %s: %w", path, e))
				// A missing file is not an active include, so a repeat is not a cycle.
				delete(seen, p)
			} else if e != nil && !os.IsNotExist(e) {
				return strings.Join(lines, "\n"), missing, e
			}
			lines = append(lines, extra)
		} else {
			lines = append(lines, line)
		}
	}
	delete(seen, path)
	return strings.Join(lines, "\n"), missing, nil
}
func (c *Collector) Ghostty(ctx context.Context) model.Source {
	s := source("ghostty")
	s.Coverage = "Config-resolved bindings; running terminal reload/selection/search state is unverified."
	binary := c.Config.GhosttyBinary
	if binary == "" {
		binary = "ghostty"
		if _, e := exec.LookPath(binary); e != nil && runtime.GOOS == "darwin" {
			binary = "/Applications/Ghostty.app/Contents/MacOS/ghostty"
		}
	}
	raw, err := c.Run(ctx, binary, "+list-keybinds", "--plain")
	diagnostic(&s, err)
	s.Bindings = ParseGhostty(raw, "Ghostty resolved config")
	config, missing, e := ghosttyConfig(c.Config.Ghostty, map[string]bool{})
	for _, err := range missing {
		diagnostic(&s, err)
	}
	if e != nil && !os.IsNotExist(e) {
		diagnostic(&s, e)
	}
	// The resolved listing drops flags, so restore explicit config metadata.
	for _, override := range ParseGhostty(config, c.Config.Ghostty) {
		found := false
		for i, b := range s.Bindings {
			if strings.Join(b.Sequence, "\x00") == strings.Join(override.Sequence, "\x00") {
				s.Bindings[i] = override
				found = true
			}
		}
		if !found {
			s.Bindings = append(s.Bindings, override)
		}
	}
	if err == nil || len(s.Bindings) > 0 {
		s.Status = "configured"
	} else {
		return c.unavailable(s)
	}
	return s
}
