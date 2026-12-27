package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"negokeyator/internal/model"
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
	if len(m.rows) != 1 {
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
	for _, size := range [][2]int{{44, 11}, {45, 12}, {80, 24}, {160, 40}} {
		updated, _ = m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m = updated.(Model)
		content := m.View().Content
		for _, line := range strings.Split(content, "\n") {
			if ansi.StringWidth(line) > size[0] && size[0] >= 45 {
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

func TestSafeNormalizesFormattingAndWhitespace(t *testing.T) {
	if got := safe("\x1b[1mservice\x1b[0m\tmode\nnext"); got != "service mode next" {
		t.Fatalf("safe() = %q", got)
	}
}

func TestHeaderSanitizesMetadataAndPreservesModeMatching(t *testing.T) {
	const mode = "service\tmode\nnext"
	s := model.Snapshot{SchemaVersion: 1, Sources: []model.Source{
		{Name: "aerospace", Status: "saved\tcopy", Bindings: []model.Binding{
			{Source: "aerospace", Sequence: []string{"alt+x"}, Action: "example", Mode: mode, Effect: "capture"},
		}},
		{Name: "zsh", Status: "configured", Bindings: []model.Binding{
			{Source: "zsh", Sequence: []string{"ctrl+x"}, Action: "example", Mode: "custom\nmap", Effect: "capture"},
		}},
	}}
	c := model.DefaultContext()
	c.App = "zsh"
	c.ZshMap = "custom\nmap"
	m := New(context.Background(), nil, c)
	updated, _ := m.Update(loaded{s})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'w', Text: "w"})
	m = updated.(Model)

	if m.Context.AeroMode != mode {
		t.Fatalf("mode changed by display sanitization: %q", m.Context.AeroMode)
	}
	if len(m.rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(m.rows))
	}
	for _, r := range m.rows {
		if r.finding.Status == "inactive" {
			t.Errorf("selected mode no longer matches %s binding", r.binding.Source)
		}
	}
	lines := strings.Split(m.View().Content, "\n")
	for i, want := range []string{"custom map", "AeroSpace=service mode next", "aerospace:saved copy"} {
		if !strings.Contains(lines[i], want) {
			t.Errorf("header line %d = %q, want %q", i, lines[i], want)
		}
	}
}
