package collect

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"negokeyator/internal/model"
)

// collectGhostty writes files to a temporary directory and collects from its "config" entry.
func collectGhostty(t *testing.T, files map[string]string, listing string, runErr error) model.Source {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := New(Config{Ghostty: filepath.Join(dir, "config"), GhosttyBinary: "fake-ghostty"})
	c.Run = func(context.Context, string, ...string) (string, error) { return listing, runErr }
	return c.Ghostty(context.Background())
}

func actions(s model.Source) string {
	var out []string
	for _, b := range s.Bindings {
		out = append(out, b.Action)
	}
	return strings.Join(out, ",")
}

func TestGhosttyMissingIncludes(t *testing.T) {
	const before, after = "keybind = ctrl+a=before\n", "\nkeybind = ctrl+x=after\n"
	tests := []struct {
		name    string
		files   map[string]string
		actions string
		missing []string
	}{
		{"required", map[string]string{"config": before + "config-file = gone" + after}, "before,after", []string{"gone"}},
		{"repeated required", map[string]string{"config": before + "config-file = gone\nconfig-file = gone" + after}, "before,after", []string{"gone", "gone"}},
		{"optional", map[string]string{"config": before + "config-file = ?gone" + after}, "before,after", nil},
		{"required inside optional", map[string]string{
			"config": before + "config-file = ?child" + after,
			"child":  "config-file = gone\nkeybind = ctrl+c=child\n",
		}, "before,child,after", []string{"gone"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := collectGhostty(t, tt.files, "", nil)
			if s.Status != "configured" || actions(s) != tt.actions {
				t.Errorf("status %q, actions %q; want configured, %q", s.Status, actions(s), tt.actions)
			}
			if len(s.Diagnostics) != len(tt.missing) {
				t.Fatalf("diagnostics %q; want %d", s.Diagnostics, len(tt.missing))
			}
			for i, name := range tt.missing {
				if d := s.Diagnostics[i]; !strings.Contains(d, "required include") || !strings.Contains(d, name) {
					t.Errorf("diagnostic %q does not report required include %q", d, name)
				}
			}
		})
	}
}

func TestGhosttyMissingRequiredIncludeWithFailingBinary(t *testing.T) {
	s := collectGhostty(t, map[string]string{"config": "config-file = gone\nkeybind = ctrl+x=after\n"}, "", errors.New("binary failed"))
	if s.Status != "configured" || actions(s) != "after" || len(s.Diagnostics) != 2 {
		t.Fatalf("got %+v", s)
	}
}

func TestGhosttyMissingIncludeKeepsLaterFlags(t *testing.T) {
	s := collectGhostty(t, map[string]string{"config": "config-file = gone\nkeybind = unconsumed:ctrl+x=ignore\n"}, "keybind = ctrl+x=ignore\n", nil)
	if len(s.Bindings) != 1 || s.Bindings[0].Effect != "pass" {
		t.Fatalf("explicit flag lost: %+v", s.Bindings)
	}
}

func TestGhosttyAbsentTopLevelConfigIsQuiet(t *testing.T) {
	s := collectGhostty(t, nil, "keybind = ctrl+x=listed\n", nil)
	if s.Status != "configured" || actions(s) != "listed" || len(s.Diagnostics) != 0 {
		t.Fatalf("got %+v", s)
	}
}
