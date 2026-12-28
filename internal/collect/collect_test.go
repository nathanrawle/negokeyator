package collect

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"negokeyator/internal/model"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHerdrDefaultsAndOverrides(t *testing.T) {
	defaults := HerdrDefaults("[keys]\n# prefix = \"ctrl+b\"\n# new_tab = \"prefix+c\"\n# previous_tab = \"prefix+p\"\n[server]")
	bindings, e := ParseHerdr([]byte("[keys]\nprefix=\"ctrl+backslash\"\nprevious_tab=[\"prefix+h\",\"ctrl+alt+left\"]\nswitch_tab=\"prefix+1..9\"\n[[keys.command]]\nkey=\"ctrl+alt+j\"\ndescription=\"agent 1\"\ncommand=\"ignored\"\n"), defaults, "fixture")
	if e != nil {
		t.Fatal(e)
	}
	seen := map[string]bool{}
	for _, b := range bindings {
		seen[b.Keys()] = true
	}
	for _, key := range []string{"ctrl+\\ → c", "ctrl+\\ → h", "ctrl+alt+left", "ctrl+\\ → 9", "ctrl+alt+j"} {
		if !seen[key] {
			t.Error(key)
		}
	}
	if seen["ctrl+\\ → p"] {
		t.Fatal("override retained old default")
	}
}
func TestHerdrSourceEvidence(t *testing.T) {
	const custom = "[keys]\nprefix=\"ctrl+a\"\nnew_tab=\"ctrl+alt+t\"\n"
	const installed = "[keys]\n# prefix = \"ctrl+x\"\n# new_tab = \"prefix+c\"\n[server]\n"
	saved := model.Snapshot{SchemaVersion: model.SchemaVersion, Sources: []model.Source{{
		Name: "herdr", Status: "configured", Coverage: "saved coverage",
		Bindings: []model.Binding{{Source: "herdr", Sequence: []string{"ctrl+s"}, Action: "saved action"}},
	}}}
	savedJSON, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, config, defaults string
		saved                  bool
		status, key, coverage  string
	}{
		{name: "no evidence", status: "unavailable"},
		{name: "saved fallback", saved: true, status: "saved", key: "ctrl+s", coverage: "saved coverage"},
		{name: "custom only", config: custom, saved: true, status: "configured", key: "ctrl+alt+t", coverage: "Custom config only"},
		{name: "defaults only", defaults: installed, saved: true, status: "configured", key: "ctrl+x → c", coverage: "installed defaults"},
		{name: "custom and defaults", config: custom, defaults: installed, status: "configured", key: "ctrl+alt+t", coverage: "installed defaults"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			config := filepath.Join(dir, "config.toml")
			if tc.config != "" {
				if err := os.WriteFile(config, []byte(tc.config), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.saved {
				if err := os.WriteFile(filepath.Join(dir, "herdr.json"), savedJSON, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			run := func(_ context.Context, name string, args ...string) (string, error) {
				if name == "herdr" && len(args) == 1 && args[0] == "--default-config" && tc.defaults != "" {
					return tc.defaults, nil
				}
				return "", errors.New("herdr command failed")
			}
			c := Collector{Config: Config{Herdr: config, StateDir: dir}, Run: run}
			s := c.Herdr(context.Background())
			if s.Status != tc.status || !strings.Contains(s.Coverage, tc.coverage) {
				t.Fatalf("status=%q coverage=%q", s.Status, s.Coverage)
			}
			found := false
			for _, b := range s.Bindings {
				found = found || b.Keys() == tc.key
			}
			if tc.key == "" && len(s.Bindings) != 0 || tc.key != "" && !found {
				t.Fatalf("want key %q, got %v", tc.key, s.Bindings)
			}
			diagnostics := strings.Join(s.Diagnostics, "\n")
			if tc.defaults == "" && !strings.Contains(diagnostics, "herdr command failed") {
				t.Errorf("missing command diagnostic: %q", diagnostics)
			}
			if tc.config == "" && tc.defaults == "" && !strings.Contains(diagnostics, config) {
				t.Errorf("missing config diagnostic: %q", diagnostics)
			}
		})
	}
}
func TestTmuxStructuredTables(t *testing.T) {
	raw := "root\tC-j\tselect-pane -t 1\t0\t\nprefix\tM-Left\tresize-pane -L 5\t1\tResize\nmove\th\tmove-pane -L 5\t1\tMove\nroot\tC-b\tsend-keys C-b\t0\t\n"
	bs := ParseTmux(raw, []string{"C-\\", "None"})
	if len(bs) != 5 {
		t.Fatal(bs)
	}
	if bs[2].Keys() != "ctrl+\\ → alt+left" {
		t.Fatal(bs[2])
	}
	if bs[4].Effect != "pass" {
		t.Fatal(bs[4])
	}
}
func TestGhosttyTransformsAndFlags(t *testing.T) {
	bs := ParseGhostty("keybind = alt+arrow_left=esc:b\nkeybind = unconsumed:ctrl+x=ignore\nkeybind = performable:shift+arrow_left=adjust_selection:left\nkeybind = global:alt+`=toggle_quick_terminal", "fixture")
	if bs[0].Effect != "transform" || bs[0].Output[0] != "alt+b" || bs[1].Effect != "pass" || bs[2].Effect != "conditional" || bs[3].Scope != "global" {
		t.Fatal(bs)
	}
}
func TestZshMapsMacrosAndAliases(t *testing.T) {
	s := ParseZsh("bindkey -A emacs main\nbindkey -M emacs \"^F\" forward-char\nbindkey -s -M emacs \"^[j\" \"tmux-sessionizer -s 0\\n\"\nzle -N custom function\n")
	if len(s.Bindings) != 4 {
		t.Fatal(s.Bindings)
	}
	if s.Bindings[0].Keys() != "ctrl+f" || s.Bindings[1].Keys() != "alt+j" || !strings.Contains(s.Bindings[1].Action, "shell text") {
		t.Fatal(s)
	}
}
func TestNvimCallbacksAndBuffers(t *testing.T) {
	s, e := ParseNvim([]byte(`{"name":"nvim","status":"live","bindings":[{"source":"nvim","lhs":"<M-N>","action":"Harpoon next","mode":"n","buffer":7,"effect":"capture"}]}`))
	if e != nil {
		t.Fatal(e)
	}
	if s.Bindings[0].Keys() != "alt+shift+n" || s.Bindings[0].Buffer != 7 {
		t.Fatal(s)
	}
}
func TestMacOSDisabledAndCompanion(t *testing.T) {
	bs, e := ParseMacOS([]byte(`{"AppleSymbolicHotKeys":{"79":{"enabled":false,"value":{"parameters":[65535,123,8650752]}},"80":{"enabled":true,"value":{"parameters":[65535,123,8781824]}}}}`), "fixture")
	if e != nil || len(bs) != 1 || bs[0].Effect != "conditional" || bs[0].Keys() != "ctrl+shift+left" {
		t.Fatal(bs, e)
	}
}

func TestSnapshotRoundTripDoesNotDuplicateNativeMaps(t *testing.T) {
	source := model.Source{Name: "nvim", Bindings: NvimDefaults()}
	raw, _ := json.Marshal(source)
	parsed, err := ParseNvim(raw)
	if err != nil || len(parsed.Bindings) != len(source.Bindings) {
		t.Fatal(len(parsed.Bindings), len(source.Bindings), err)
	}
}

func TestShellEscapeSequences(t *testing.T) {
	for raw, want := range map[string]string{"^[^?": "alt+backspace", "^[[1;5D": "ctrl+left", "^\\": "ctrl+\\", "^[^K": "ctrl+alt+k"} {
		keys := ZshSequence(raw)
		if len(keys) != 1 || keys[0] != want {
			t.Errorf("%q: %v != %s", raw, keys, want)
		}
	}
	s := ParseZsh("bindkey -M emacs \"\\M-x\" custom-widget")
	if len(s.Bindings) != 1 || s.Bindings[0].Effect != "conditional" {
		t.Fatal(s)
	}
}

func TestZshImplicitMainMapAndAliasDeduplication(t *testing.T) {
	s := ParseZsh("bindkey -A emacs main\nbindkey -M emacs \"^F\" forward-char\nbindkey \"^F\" forward-char\nbindkey -N temporary\n")
	if len(s.Bindings) != 2 {
		t.Fatal(s.Bindings)
	}
	main := ParseZsh("bindkey \"^F\" custom-widget")
	if len(main.Bindings) != 1 || main.Bindings[0].Mode != "main" {
		t.Fatal(main)
	}
}
func TestSavedFallbackPreservesIncompleteCoverage(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	c := &Collector{
		Config: Config{AeroSpace: missing, Ghostty: missing, GhosttyBinary: "ghostty", StateDir: missing, Snapshots: []string{"../../testdata/incomplete.json"}},
		Run: func(context.Context, string, ...string) (string, error) {
			return "", errors.New("live query failed")
		},
	}
	ctx := context.Background()
	for _, test := range []struct {
		source model.Source
		status string
	}{{c.AeroSpace(ctx), "saved"}, {c.Ghostty(ctx), "unavailable"}, {c.Nvim(ctx), "partial"}, {c.Zsh(ctx), "saved"}} {
		s := test.source
		if s.Status != test.status {
			t.Errorf("%s status = %q, want %q", s.Name, s.Status, test.status)
		}
		if !strings.Contains(strings.Join(s.Diagnostics, "\n"), "Saved export;") || !strings.HasPrefix(s.Coverage, "Fixture") {
			t.Errorf("saved provenance lost: %+v", s)
		}
	}
}
func TestSavedNvimDefaultsOnlyStaysPartial(t *testing.T) {
	dir := t.TempDir()
	raw := `{"schema_version":1,"sources":[{"name":"nvim","status":"partial","coverage":"Fixture defaults only","bindings":[]}]}`
	if err := os.WriteFile(filepath.Join(dir, "nvim.json"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	s := (&Collector{Config: Config{StateDir: dir}}).Nvim(context.Background())
	if s.Status != "partial" || s.Coverage != "Fixture defaults only" || !strings.Contains(strings.Join(s.Diagnostics, "\n"), "Saved export;") {
		t.Fatalf("status %q, coverage %q, diagnostics %v", s.Status, s.Coverage, s.Diagnostics)
	}
}

func TestCappedBufferBoundary(t *testing.T) {
	b := cappedBuffer{max: 4}
	for _, chunk := range []string{"ab", "cd", ""} {
		if n, err := b.Write([]byte(chunk)); n != len(chunk) || err != nil {
			t.Fatalf("Write(%q) = %d, %v", chunk, n, err)
		}
	}
	if n, err := b.Write([]byte("e")); n != 0 || err == nil || err.Error() != "command output exceeds limit" {
		t.Fatalf("write past limit = %d, %v", n, err)
	}
	if got := b.String(); got != "abcd" {
		t.Fatalf("retained %q", got)
	}
}
func TestCappedBufferOnlyExposesWrite(t *testing.T) {
	var w io.Writer = &cappedBuffer{}
	if _, ok := w.(io.ReaderFrom); ok {
		t.Fatal("cappedBuffer must not implement io.ReaderFrom")
	}
	if _, ok := w.(io.StringWriter); ok {
		t.Fatal("cappedBuffer must not implement io.StringWriter")
	}
}
