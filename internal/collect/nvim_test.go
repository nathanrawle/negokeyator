package collect

import (
	"context"
	"strings"
	"testing"
)

func TestSavedNvimHonorsNewestEmptyExport(t *testing.T) {
	c := &Collector{Config: Config{
		StateDir:  t.TempDir(),
		Snapshots: []string{"../../testdata/nvim-older-mapped.json", "../../testdata/nvim-newer-empty.json"},
	}}
	s := c.Nvim(context.Background())
	if s.CollectedAt.Unix() != 200 || s.Coverage != "Newer fixture" || s.Status != "saved" {
		t.Errorf("selected %q at %d with status %q", s.Coverage, s.CollectedAt.Unix(), s.Status)
	}
	if !strings.Contains(strings.Join(s.Diagnostics, "\n"), "Saved export;") {
		t.Errorf("saved provenance lost: %v", s.Diagnostics)
	}
	if len(s.Bindings) != len(NvimDefaults()) {
		t.Errorf("got %d bindings, want %d defaults", len(s.Bindings), len(NvimDefaults()))
	}
	for _, b := range s.Bindings {
		if b.Scope != "builtin" {
			t.Errorf("old runtime mapping restored: %+v", b)
		}
	}
}
