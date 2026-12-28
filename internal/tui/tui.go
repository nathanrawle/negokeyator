package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"negokeyator/internal/analyze"
	"negokeyator/internal/model"
	"negokeyator/internal/probe"
)

type Load func(context.Context) model.Snapshot
type loaded struct{ snapshot model.Snapshot }
type tested struct {
	result probe.Result
	err    error
}
type row struct {
	binding model.Binding
	finding analyze.Finding
}
type Model struct {
	ctx                                  context.Context
	load                                 Load
	snapshot                             model.Snapshot
	bindings                             []model.Binding
	rows                                 []row
	Context                              model.Context
	width, height, cursor                int
	query, sourceFilter                  string
	search, conflicts, loading, enhanced bool
	modal                                string
	scroll                               int
	notice                               string
	testResult                           probe.Result
}

func New(ctx context.Context, load Load, c model.Context) Model {
	return Model{ctx: ctx, load: load, Context: c, width: 100, height: 30, loading: true, sourceFilter: "all"}
}
func (m Model) Init() tea.Cmd   { return m.reload() }
func (m Model) reload() tea.Cmd { return func() tea.Msg { return loaded{m.load(m.ctx)} } }
func safe(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(s))
}
func fit(s string, w int) string {
	s = ansi.Truncate(safe(s), max(0, w), "…")
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}
func color(status, s string) string {
	if os.Getenv("NO_COLOR") != "" {
		return s
	}
	code := map[string]string{"captured": "31", "transformed": "36", "conditional/uncertain": "33", "available": "32", "inactive": "90"}[status]
	if code == "" {
		code = "37"
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}
func (m *Model) rebuild() {
	m.rows = nil
	missing := []string{}
	for _, s := range m.snapshot.Sources {
		active := s.Name == "macos" || s.Name == "aerospace" || s.Name == "ghostty" || s.Name == m.Context.Multiplexer
		if active && s.Status == "unavailable" {
			missing = append(missing, s.Name)
		}
	}
	for _, b := range m.bindings {
		if m.sourceFilter != "all" && b.Source != m.sourceFilter {
			continue
		}
		f := analyze.Evaluate(b, m.bindings, m.Context)
		relevant := []string{}
		label := "Upstream"
		for _, name := range missing {
			if analyze.CoverageAffects(name, b.Source) {
				relevant = append(relevant, name)
				if !analyze.Upstream(name, b.Source) {
					label = "Relevant"
				}
			}
		}
		if f.Status == "available" && len(relevant) > 0 {
			f.Status = "conditional/uncertain"
			f.Steps = append(f.Steps, label+" coverage unavailable: "+strings.Join(relevant, ", "))
		}
		if m.conflicts && (f.Status == "available" || f.Status == "inactive") {
			continue
		}
		haystack := strings.ToLower(b.Keys() + " " + b.Source + " " + b.Action + " " + b.Mode + " " + f.Status)
		if m.query != "" && !strings.Contains(haystack, strings.ToLower(m.query)) {
			continue
		}
		m.rows = append(m.rows, row{b, f})
	}
	sort.SliceStable(m.rows, func(i, j int) bool {
		a, b := m.rows[i], m.rows[j]
		if (a.finding.Status == "inactive") != (b.finding.Status == "inactive") {
			return a.finding.Status != "inactive"
		}
		if a.binding.Source != b.binding.Source {
			return a.binding.Source < b.binding.Source
		}
		if a.binding.Keys() != b.binding.Keys() {
			return a.binding.Keys() < b.binding.Keys()
		}
		return a.binding.Mode < b.binding.Mode
	})
	m.cursor = min(m.cursor, max(0, len(m.rows)-1))
}
func cycle(value string, values []string) string {
	if len(values) == 0 {
		return value
	}
	i := slices.Index(values, value)
	return values[(i+1)%len(values)]
}
func (m Model) modes(source string) []string {
	values := []string{}
	for _, b := range m.bindings {
		if b.Source == source && b.Mode != "" && !slices.Contains(values, b.Mode) {
			values = append(values, b.Mode)
		}
	}
	sort.Strings(values)
	return values
}
func (m *Model) changeMode() {
	if m.Context.App == "nvim" {
		m.Context.NvimMode = cycle(m.Context.NvimMode, []string{"n", "i", "x", "s", "o", "c", "t"})
	} else {
		m.Context.ZshMap = cycle(m.Context.ZshMap, m.modes("zsh"))
	}
}
func (m *Model) changeTable() {
	switch m.Context.Multiplexer {
	case "tmux":
		m.Context.TmuxTable = cycle(m.Context.TmuxTable, m.modes("tmux"))
	case "herdr":
		m.Context.HerdrMode = cycle(m.Context.HerdrMode, []string{"terminal", "prefix", "navigate", "copy", "resize"})
	}
}
func (m *Model) changeBuffer() {
	values := []int{0}
	for _, b := range m.bindings {
		if b.Source == "nvim" && b.Buffer != 0 && !slices.Contains(values, b.Buffer) {
			values = append(values, b.Buffer)
		}
	}
	sort.Ints(values)
	m.Context.Buffer = values[(slices.Index(values, m.Context.Buffer)+1)%len(values)]
}
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case loaded:
		if len(m.snapshot.Sources) == 0 && m.Context.App == "nvim" {
			for _, s := range msg.snapshot.Sources {
				if s.Name == "nvim" {
					m.Context.Buffer = s.CurrentBuffer
				}
			}
		}
		m.snapshot = msg.snapshot
		m.bindings = analyze.Flatten(m.snapshot)
		m.loading = false
		m.notice = ""
		m.rebuild()
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case tested:
		m.testResult = msg.result
		m.modal = "result"
		m.scroll = 0
		m.notice = ""
		if msg.err != nil {
			m.notice = msg.err.Error()
		}
	case tea.KeyPressMsg:
		key := msg.String()
		if key == "ctrl+c" {
			return m, tea.Quit
		}
		if m.modal != "" {
			if key == "esc" || key == "escape" || key == "q" {
				m.modal = ""
				m.scroll = 0
				return m, nil
			}
			if m.modal == "probe" {
				if key == "e" {
					m.enhanced = !m.enhanced
				}
				if key == "enter" {
					expected := ""
					if len(m.rows) > 0 {
						r := m.rows[m.cursor]
						expected = safe(r.binding.Keys() + " → " + r.binding.Action + " [" + r.finding.Status + "]")
					}
					command := &tester{ctx: m.ctx, opts: probe.Options{Duration: 10 * time.Second, Enhanced: m.enhanced, Expected: expected}}
					return m, tea.Exec(command, func(err error) tea.Msg { return tested{command.result, err} })
				}
			}
			if key == "up" || key == "k" {
				m.scroll = max(0, m.scroll-1)
			}
			if key == "down" || key == "j" {
				m.scroll++
			}
			return m, nil
		}
		if m.search {
			switch key {
			case "esc", "escape", "enter":
				m.search = false
			case "backspace":
				rr := []rune(m.query)
				if len(rr) > 0 {
					m.query = string(rr[:len(rr)-1])
				}
			case "space":
				m.query += " "
			default:
				if text := msg.Key().Text; text != "" {
					m.query += text
				} else if len([]rune(key)) == 1 {
					m.query += key
				}
			}
			m.cursor = 0
			m.rebuild()
			return m, nil
		}
		switch key {
		case "q":
			return m, tea.Quit
		case "up", "k":
			m.cursor = max(0, m.cursor-1)
		case "down", "j":
			m.cursor = min(max(0, len(m.rows)-1), m.cursor+1)
		case "pgdown", "pagedown":
			m.cursor = min(max(0, len(m.rows)-1), m.cursor+max(1, m.height-14))
		case "pgup", "pageup":
			m.cursor = max(0, m.cursor-max(1, m.height-14))
		case "home", "g":
			m.cursor = 0
		case "end", "G":
			m.cursor = max(0, len(m.rows)-1)
		case "/":
			m.search = true
		case "esc", "escape":
			m.query = ""
			m.rebuild()
		case "f":
			m.conflicts = !m.conflicts
			m.cursor = 0
			m.rebuild()
		case "n":
			m.Context.Multiplexer = cycle(m.Context.Multiplexer, []string{"none", "tmux", "herdr"})
			m.Context.TmuxTable = "root"
			m.Context.HerdrMode = "terminal"
			m.rebuild()
		case "a":
			m.Context.App = cycle(m.Context.App, []string{"nvim", "zsh"})
			m.rebuild()
		case "m":
			m.changeMode()
			m.rebuild()
		case "b":
			m.changeBuffer()
			m.rebuild()
		case "w":
			m.Context.AeroMode = cycle(m.Context.AeroMode, m.modes("aerospace"))
			m.rebuild()
		case "t":
			m.changeTable()
			m.rebuild()
		case "s":
			values := []string{"all"}
			for _, s := range m.snapshot.Sources {
				values = append(values, s.Name)
			}
			m.sourceFilter = cycle(m.sourceFilter, values)
			m.cursor = 0
			m.rebuild()
		case "r":
			if !m.loading {
				m.loading = true
				return m, m.reload()
			}
		case "enter":
			m.modal = "details"
			m.scroll = 0
		case "d":
			m.modal = "sources"
			m.scroll = 0
		case "p":
			m.modal = "probe"
			m.scroll = 0
		case "?":
			m.modal = "help"
			m.scroll = 0
		}
	}
	return m, nil
}
func (m Model) coverage() string {
	var parts []string
	for _, s := range m.snapshot.Sources {
		parts = append(parts, s.Name+":"+s.Status)
	}
	return strings.Join(parts, "  ")
}
func (m Model) details() []string {
	if len(m.rows) == 0 {
		return []string{"No selected binding."}
	}
	r := m.rows[m.cursor]
	b := r.binding
	lines := []string{b.Source + " / " + b.Keys() + " / " + r.finding.Status, "Action: " + b.Action, "Capture chain (prediction): macOS / AeroSpace → Ghostty → " + m.Context.Multiplexer + " → " + m.Context.App}
	lines = append(lines, r.finding.Steps...)
	lines = append(lines, fmt.Sprintf("Mode: %s   scope: %s   buffer: %d", b.Mode, b.Scope, b.Buffer), "Origin: "+b.Origin)
	for _, s := range m.snapshot.Sources {
		if s.Name == b.Source {
			lines = append(lines, "Source: "+s.Status+"  collected "+s.CollectedAt.Format(time.RFC3339), "Coverage: "+s.Coverage)
			lines = append(lines, s.Diagnostics...)
		}
	}
	return lines
}
func (m Model) modalLines() []string {
	switch m.modal {
	case "details":
		return m.details()
	case "sources":
		lines := []string{"SOURCE COVERAGE"}
		for _, s := range m.snapshot.Sources {
			lines = append(lines, "", s.Name+" — "+s.Status+" — "+s.Version, s.CollectedAt.Format(time.RFC3339), s.Coverage)
			lines = append(lines, s.Diagnostics...)
		}
		return lines
	case "help":
		return []string{"negokeyator controls", "", "j/k or arrows: select binding; Enter: full details", "/: search; Esc: clear search; f: conflicts only; s: source filter", "n: multiplexer (none / tmux / Herdr); a: foreground app (Neovim / Zsh)", "m: app mode / shell keymap; b: Neovim buffer (0 = global only)", "t: multiplexer key table / mode; w: AeroSpace mode", "d: source coverage and diagnostics; r: refresh", "p: key tester preview; q: quit", "", "Context controls analyze a scenario; they do not change application settings.", "Available means no known capture in the collected coverage, not verified delivery.", "Native Neovim maps cover modifier/navigation shortcuts, not the entire Vim grammar.", "Saved exports cannot include contexts or plugins not loaded when exported."}
	case "probe":
		mode := "baseline"
		if m.enhanced {
			mode = "enhanced requested"
		}
		lines := []string{"KEY TESTER PREVIEW", "", "Enter starts a ten-second raw capture window; Esc cancels.", "e toggles keyboard reporting: " + mode, "", "Actual environment: " + probe.Environment(), "Your OS, terminal, and multiplexer shortcuts still execute normally.", "The tester observes only its own terminal input; no event does not prove a capturer.", "It does not measure Neovim mappings while this app is in the foreground.", "", "Selected prediction:"}
		return append(lines, m.details()...)
	case "result":
		lines := []string{"KEY TEST OBSERVATIONS", "Actual environment: " + m.testResult.Environment, "Selected prediction: " + m.testResult.Expected}
		if m.notice != "" {
			lines = append(lines, "Error: "+m.notice)
		}
		if len(m.testResult.Events) == 0 {
			lines = append(lines, "No event received; upstream capture is possible but not proven.")
		}
		for _, e := range m.testResult.Events {
			line := fmt.Sprintf("%s   %-24s bytes=%s   %s %s", e.At.Format("15:04:05.000"), e.Key, e.Hex, e.Protocol, e.Type)
			if len(e.Aliases) > 0 {
				line += " aliases=" + strings.Join(e.Aliases, ",")
			}
			lines = append(lines, line)
		}
		if m.testResult.Truncated {
			lines = append(lines, "Capture limit reached; observations are incomplete.")
		}
		return lines
	}
	return nil
}
func wrap(lines []string, width int) []string {
	var out []string
	for _, line := range lines {
		line = safe(line)
		if line == "" {
			out = append(out, "")
			continue
		}
		for ansi.StringWidth(line) > width {
			part := ansi.Truncate(line, width, "")
			if part == "" {
				break
			}
			out = append(out, part)
			line = strings.TrimPrefix(line, part)
		}
		out = append(out, line)
	}
	return out
}
func (m Model) View() tea.View {
	var lines []string
	if m.width < 45 || m.height < 12 {
		v := tea.NewView("negokeyator: enlarge the terminal to at least 45×12. Press q to quit.")
		v.AltScreen = true
		return v
	}
	// Sanitize only for display; context values must stay raw to match binding modes.
	lines = append(lines,
		safe("negokeyator  |  "+m.Context.String()),
		safe(fmt.Sprintf("AeroSpace=%s  table=%s  Herdr=%s  buffer=%d  source=%s", m.Context.AeroMode, m.Context.TmuxTable, m.Context.HerdrMode, m.Context.Buffer, m.sourceFilter)),
		safe(m.coverage()),
	)
	if m.modal != "" {
		content := wrap(m.modalLines(), m.width-2)
		space := max(1, m.height-5)
		start := min(m.scroll, max(0, len(content)-space))
		lines = append(lines, content[start:min(len(content), start+space)]...)
		for len(lines) < m.height-1 {
			lines = append(lines, "")
		}
		lines = append(lines, "Esc/q: return   j/k: scroll")
	} else {
		label := "all bindings"
		if m.conflicts {
			label = "conflicts only"
		}
		query := "/" + m.query
		if m.search {
			query += "▏"
		}
		lines = append(lines, fmt.Sprintf("%s  |  %d rows  |  %s", label, len(m.rows), query))
		if m.loading {
			lines = append(lines, "Collecting bindings…")
		} else {
			keyWidth := min(28, max(16, m.width/4))
			statusWidth := 21
			sourceWidth := 10
			modeWidth := 9
			actionWidth := max(1, m.width-keyWidth-statusWidth-sourceWidth-modeWidth-3)
			lines = append(lines, "  "+fit("KEY / SEQUENCE", keyWidth)+fit("STATUS", statusWidth)+fit("SOURCE", sourceWidth)+fit("MODE", modeWidth)+"ACTION")
			space := max(1, m.height-14)
			start := max(0, m.cursor-space/2)
			start = min(start, max(0, len(m.rows)-space))
			for i := start; i < min(len(m.rows), start+space); i++ {
				r := m.rows[i]
				marker := "  "
				if i == m.cursor {
					marker = "› "
				}
				line := marker + fit(r.binding.Keys(), keyWidth) + color(r.finding.Status, fit(r.finding.Status, statusWidth)) + fit(r.binding.Source, sourceWidth) + fit(r.binding.Mode, modeWidth) + fit(r.binding.Action, actionWidth)
				lines = append(lines, line)
			}
			if len(m.rows) == 0 {
				lines = append(lines, "No matching bindings. Esc clears search; f changes the conflict filter.")
			}
			for len(lines) < m.height-8 {
				lines = append(lines, "")
			}
			lines = append(lines, strings.Repeat("─", m.width))
			detail := wrap(m.details(), m.width)
			lines = append(lines, detail[:min(5, len(detail))]...)
		}
		for len(lines) < m.height-2 {
			lines = append(lines, "")
		}
		lines = append(lines, "j/k select  / search  f conflicts  n mux  a app  m mode  s source  Enter details", "p test  d diagnostics  r refresh  ? help  q quit  |  available = prediction")
	}
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, m.width, "")
	}
	if len(lines) > m.height {
		lines = lines[:m.height]
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	return v
}

type tester struct {
	ctx    context.Context
	opts   probe.Options
	result probe.Result
	out    io.Writer
}

func (t *tester) Run() error {
	var err error
	t.result, err = probe.Open(t.ctx, t.out, t.opts)
	return err
}
func (t *tester) SetStdin(io.Reader)    {}
func (t *tester) SetStdout(w io.Writer) { t.out = w }
func (t *tester) SetStderr(io.Writer)   {}
