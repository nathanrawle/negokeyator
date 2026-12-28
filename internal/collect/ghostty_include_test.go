package collect

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGhosttyIncludeStack(t *testing.T) {
	const before, after = "keybind = ctrl+a=before\n", "keybind = ctrl+x=after\n"
	var many strings.Builder
	for i := range 40 {
		fmt.Fprintf(&many, "config-file = ?gone%d\n", i)
	}
	tests := []struct {
		name    string
		files   map[string]string
		actions string
		cycle   string
	}{
		{"repeated missing optional", map[string]string{
			"config": before + "config-file = ?gone\nconfig-file = ?gone\n" + after,
		}, "before,after", ""},
		{"missing optional repeated across files", map[string]string{
			"config": before + "config-file = ?gone\nconfig-file = child\n" + after,
			"child":  "config-file = ?gone\nkeybind = ctrl+c=child\n",
		}, "before,child,after", ""},
		{"many missing optional", map[string]string{"config": before + many.String() + after}, "before,after", ""},
		{"self cycle", map[string]string{"config": before + "config-file = config\n" + after}, "before", "config"},
		{"optional self cycle", map[string]string{"config": before + "config-file = ?config\n" + after}, "before", "config"},
		{"indirect cycle", map[string]string{
			"config": before + "config-file = ?gone\nconfig-file = child\n" + after,
			"child":  "config-file = ?gone\nconfig-file = config\n",
		}, "before", "config"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, text := range tt.files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			c := New(Config{Ghostty: filepath.Join(dir, "config"), GhosttyBinary: "fake-ghostty"})
			c.Run = func(context.Context, string, ...string) (string, error) { return "", nil }
			s := c.Ghostty(context.Background())

			var got []string
			for _, b := range s.Bindings {
				got = append(got, b.Action)
			}
			if actions := strings.Join(got, ","); actions != tt.actions {
				t.Errorf("actions %q; want %q", actions, tt.actions)
			}
			if tt.cycle == "" {
				if len(s.Diagnostics) != 0 {
					t.Errorf("unexpected diagnostics %q", s.Diagnostics)
				}
				return
			}
			want := "Ghostty include cycle: " + filepath.Join(dir, tt.cycle)
			if len(s.Diagnostics) != 1 || !strings.Contains(s.Diagnostics[0], want) {
				t.Errorf("diagnostics %q; want one containing %q", s.Diagnostics, want)
			}
		})
	}
}
