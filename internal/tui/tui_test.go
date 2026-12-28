package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"negokeyator/internal/model"
	"negokeyator/internal/probe"
)

func sample() model.Snapshot {
	return model.Snapshot{SchemaVersion: 1, CollectedAt: time.Now(), Sources: []model.Source{{Name: "herdr", Status: "configured", Bindings: []model.Binding{{Source: "herdr", Sequence: []string{"ctrl+o"}, Action: "next pane", Mode: "terminal", Effect: "capture"}}}, {Name: "nvim", Status: "live", Bindings: []model.Binding{{Source: "nvim", Sequence: []string{"ctrl+o"}, Action: "older jump", Mode: "n", Effect: "capture"}, {Source: "nvim", Sequence: []string{"alt+shift+n"}, Action: "Harpoon next", Mode: "n", Effect: "capture"}}}}}
}
func TestTableSearchProfilesAndResize(t *testing.T) {
	c := model.DefaultContext()
	c.Multiplexer = "herdr"
	m := New(context.Background(), nil, c)
	updated, _ := m.Update(loaded{sample()})
	m = updated.(Model)
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "captured") || !strings.Contains(view, "older jump") {
		t.Fatal(view)
	}
	m.query = "Harpoon"
	m.rebuild()
	if len(m.rows) != 1 || m.rows[0].binding.Action != "Harpoon next" {
		t.Fatal(m.rows)
	}
	m.query = ""
	m.Context.Multiplexer = "tmux"
	m.rebuild()
	for _, r := range m.rows {
		if r.binding.Source == "herdr" && r.finding.Status != "inactive" {
			t.Fatal(r)
		}
	}
	for _, size := range [][2]int{{44, 12}, {45, 11}, {45, 12}, {80, 24}, {160, 40}} {
		updated, _ = m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m = updated.(Model)
		content := m.View().Content
		if size[0] < 45 || size[1] < 12 {
			if !strings.Contains(content, "enlarge the terminal to at least 45×12") {
				t.Errorf("missing resize prompt at %v: %q", size, content)
			}
			continue
		}
		for _, line := range strings.Split(content, "\n") {
			if ansi.StringWidth(line) > size[0] {
				t.Errorf("line overflow: %q", line)
			}
		}
	}
}
func TestUntrustedTextAndCoverage(t *testing.T) {
	s := sample()
	s.Sources[1].Bindings[0].Action = "unsafe\x1b]52;c;payload\a text"
	s.Sources = append(s.Sources, model.Source{Name: "aerospace", Status: "unavailable"})
	m := New(context.Background(), nil, model.DefaultContext())
	updated, _ := m.Update(loaded{s})
	m = updated.(Model)
	for _, r := range m.rows {
		if r.binding.Source == "nvim" && r.finding.Status == "available" {
			t.Fatal("missing upstream source shown as conflict-free")
		}
	}
	if got := m.View().Content; strings.Contains(got, "\x1b]52") {
		t.Fatal("terminal escape injected")
	}
}

func TestSuccessfulProbeClearsPreviousError(t *testing.T) {
	m := New(context.Background(), nil, model.DefaultContext())
	updated, _ := m.Update(tested{err: errors.New("probe failed")})
	m = updated.(Model)
	if text := strings.Join(m.modalLines(), "\n"); !strings.Contains(text, "Error: probe failed") {
		t.Fatalf("failed probe did not show its error:\n%s", text)
	}
	updated, _ = m.Update(tested{result: probe.Result{Events: []probe.Event{{Key: "ctrl+o"}}}})
	m = updated.(Model)
	text := strings.Join(m.modalLines(), "\n")
	if strings.Contains(text, "Error:") {
		t.Errorf("successful probe still shows the previous error:\n%s", text)
	}
	if !strings.Contains(text, "ctrl+o") {
		t.Errorf("successful probe did not show its event:\n%s", text)
	}
}
