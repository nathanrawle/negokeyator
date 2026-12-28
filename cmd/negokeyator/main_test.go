package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"negokeyator/internal/model"
	"negokeyator/internal/tui"
)

func TestInvalidArgumentsNeverStartTerminalUI(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, args := range [][]string{{"--profile", "both"}, {"probe", "--seconds", "NaN"}, {"probe", "--seconds", "0"}} {
		if err := run(context.Background(), args); err == nil {
			t.Fatal(args)
		}
	}
}
func TestInvalidSnapshotFailsBeforeLiveCollection(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	path := filepath.Join(tmp, "invalid.json")
	if err := os.WriteFile(path, []byte(`{"schema_version":99,"sources":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	err := run(context.Background(), []string{"collect", "--snapshot", path})
	if err == nil || !strings.Contains(err.Error(), "unsupported snapshot schema") {
		t.Fatal(err)
	}
}
func TestOfflineImportPreservesIncompleteCoverage(t *testing.T) {
	first, err := offline([]string{"../../testdata/incomplete.json"})
	if err != nil {
		t.Fatal(err)
	}
	// Importing an exported import must neither hide gaps nor repeat the notice.
	path := filepath.Join(t.TempDir(), "again.json")
	if err = writeSnapshot(path, first); err != nil {
		t.Fatal(err)
	}
	second, err := offline([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"aerospace": "saved", "ghostty": "unavailable", "tmux": "unavailable", "herdr": "unavailable", "nvim": "partial", "zsh": "saved", "macos": "saved"}
	for _, snapshot := range []model.Snapshot{first, second} {
		if len(snapshot.Sources) != len(want) {
			t.Fatal(snapshot.Sources)
		}
		for _, s := range snapshot.Sources {
			if s.Status != want[s.Name] {
				t.Errorf("%s status = %q, want %q", s.Name, s.Status, want[s.Name])
			}
		}
	}
	for _, i := range []int{1, 4} {
		s := second.Sources[i]
		notices := strings.Count(strings.Join(s.Diagnostics, "\n"), "Saved export;")
		if notices != 1 || !strings.HasPrefix(s.Coverage, "Fixture") || s.CollectedAt.Format("2006-01-02") != "2026-10-13" {
			t.Errorf("saved provenance lost: %+v", s)
		}
	}
	if s := second.Sources[1]; s.Diagnostics[0] != "fixture: ghostty not found" {
		t.Errorf("original diagnostic lost: %v", s.Diagnostics)
	}
}
func TestOfflineMissingUpstreamStaysUncertainInUI(t *testing.T) {
	snapshot, err := offline([]string{"../../testdata/incomplete.json"})
	if err != nil {
		t.Fatal(err)
	}
	load := func(context.Context) model.Snapshot { return snapshot }
	m := tui.New(context.Background(), load, model.DefaultContext())
	updated, _ := m.Update(m.Init()())
	view := ansi.Strip(updated.View().Content)
	for _, text := range []string{"ghostty:unavailable", "nvim:partial", "Upstream coverage unavailable: ghostty"} {
		if !strings.Contains(view, text) {
			t.Errorf("missing %q in:\n%s", text, view)
		}
	}
}
