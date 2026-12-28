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

func TestMissingCoverageAffectsOnlyReachableLayers(t *testing.T) {
	binding := func(source, key, mode string) model.Source {
		return model.Source{Name: source, Status: "configured", Bindings: []model.Binding{{Source: source, Sequence: []string{key}, Action: source + " action", Mode: mode, Effect: "capture"}}}
	}
	for _, test := range []struct {
		missing string
		want    map[string]string
	}{
		{"tmux", map[string]string{"macos": "available", "ghostty": "available", "nvim": "conditional/uncertain"}},
		{"ghostty", map[string]string{"macos": "available", "tmux": "conditional/uncertain", "nvim": "conditional/uncertain"}},
		{"aerospace", map[string]string{"macos": "conditional/uncertain", "ghostty": "conditional/uncertain", "nvim": "conditional/uncertain"}},
		{"herdr", map[string]string{"macos": "available", "ghostty": "available", "nvim": "available"}},
	} {
		t.Run(test.missing, func(t *testing.T) {
			s := model.Snapshot{SchemaVersion: 1, Sources: []model.Source{{Name: test.missing, Status: "unavailable"}}}
			for _, source := range []model.Source{binding("macos", "cmd+1", ""), binding("ghostty", "cmd+2", ""), binding("tmux", "alt+3", "root"), binding("nvim", "alt+4", "n")} {
				if source.Name != test.missing {
					s.Sources = append(s.Sources, source)
				}
			}
			c := model.DefaultContext()
			c.Multiplexer = "tmux"
			m := New(context.Background(), nil, c)
			updated, _ := m.Update(loaded{s})
			m = updated.(Model)
			seen := map[string]bool{}
			for i, r := range m.rows {
				want, ok := test.want[r.binding.Source]
				if !ok {
					continue
				}
				seen[r.binding.Source] = true
				m.cursor = i
				details := strings.Join(m.details(), "\n")
				uncertain := want == "conditional/uncertain"
				label := "Upstream"
				if test.missing == "aerospace" && r.binding.Source == "macos" {
					label = "Relevant"
				}
				if r.finding.Status != want || strings.Contains(details, label+" coverage unavailable: "+test.missing) != uncertain {
					t.Errorf("%s: status %q, want %q; details:\n%s", r.binding.Source, r.finding.Status, want, details)
				}
				if uncertain && strings.Contains(details, "(available)") {
					t.Errorf("%s: details contradict status:\n%s", r.binding.Source, details)
				}
			}
			if len(seen) != len(test.want) {
				t.Fatalf("missing rows: got %v, want %v", seen, test.want)
			}
			m.conflicts = true
			m.rebuild()
			for _, r := range m.rows {
				if test.want[r.binding.Source] == "available" {
					t.Errorf("%s shown as a conflict", r.binding.Source)
				}
			}
		})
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
