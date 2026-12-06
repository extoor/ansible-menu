package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const rescanEvery = 3 * time.Second

type screen int

const (
	screenList screen = iota
	screenForm
	screenRun
)

// ---- theme (btop / lazygit-like, the same as helm-menu) ----

var (
	cAccent  = lipgloss.Color("#7aa2f7")
	cBorder  = lipgloss.Color("#3b4261")
	cFocus   = lipgloss.Color("#bb9af7")
	cText    = lipgloss.Color("#c0caf5")
	cDim     = lipgloss.Color("#565f89")
	cOK      = lipgloss.Color("#9ece6a")
	cWarn    = lipgloss.Color("#e0af68")
	cErr     = lipgloss.Color("#f7768e")
	cCmd     = lipgloss.Color("#7dcfff")
	cSelBg   = lipgloss.Color("#283457")
	cHeaderB = lipgloss.Color("#1a1b26")

	textStyle   = lipgloss.NewStyle().Foreground(cText)
	dimStyle    = lipgloss.NewStyle().Foreground(cDim)
	okStyle     = lipgloss.NewStyle().Foreground(cOK)
	warnStyle   = lipgloss.NewStyle().Foreground(cWarn)
	errStyle    = lipgloss.NewStyle().Foreground(cErr)
	cmdStyle    = lipgloss.NewStyle().Foreground(cCmd)
	accentStyle = lipgloss.NewStyle().Foreground(cAccent).Bold(true)
	selStyle    = lipgloss.NewStyle().Background(cSelBg).Foreground(cText).Bold(true)
	keyStyle    = lipgloss.NewStyle().Foreground(cHeaderB).Background(cAccent).Bold(true).Padding(0, 1)
	keyDesc     = lipgloss.NewStyle().Foreground(cDim).Padding(0, 1)
	headerStyle = lipgloss.NewStyle().Foreground(cAccent).Bold(true)
	labelStyle  = lipgloss.NewStyle().Foreground(cDim).Width(11)
)

// panel draws a rounded box with the title in the top border.
func panel(title string, body string, w, h int, focused bool) string {
	w, h = max(w, 8), max(h, 3)
	bc, tc := cBorder, cDim
	if focused {
		bc, tc = cFocus, cFocus
	}
	b := lipgloss.NewStyle().Foreground(bc)
	inner := w - 2
	t := " " + title + " "
	if ansi.StringWidth(t) > inner-2 {
		t = ansi.Truncate(t, inner-2, "…")
	}
	top := b.Render("╭─") + lipgloss.NewStyle().Foreground(tc).Bold(true).Render(t) +
		b.Render(strings.Repeat("─", max(0, inner-1-ansi.StringWidth(t)))+"╮")
	lines := strings.Split(body, "\n")
	var out strings.Builder
	out.WriteString(top + "\n")
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		if ansi.StringWidth(l) > inner {
			l = ansi.Truncate(l, inner, "…")
		}
		l += strings.Repeat(" ", inner-ansi.StringWidth(l))
		out.WriteString(b.Render("│") + l + b.Render("│") + "\n")
	}
	out.WriteString(b.Render("╰" + strings.Repeat("─", inner) + "╯"))
	return out.String()
}

func keys(pairs ...string) string {
	var b strings.Builder
	for i := 0; i+1 < len(pairs); i += 2 {
		b.WriteString(keyStyle.Render(pairs[i]) + keyDesc.Render(pairs[i+1]))
	}
	return b.String()
}

func dash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

// localTime shows a stored time in the local zone.
func localTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	t = t.Local()
	if y, m, d := time.Now().Date(); t.Year() == y && t.Month() == m && t.Day() == d {
		return "today " + t.Format("15:04")
	}
	return t.Format("2006-01-02 15:04")
}

// ---- messages ----

type rescanTickMsg struct{}
type discoveredMsg struct {
	pbs  []Playbook
	errs []error
}
type inventoryMsg struct {
	inv Inventory
	err error
}
type infoMsg struct{ ansible string }

// ---- form ----

const (
	fMode = iota
	fLimit
	fExtra
	fTags
	fSkip
	fPresets
	fCount
)

type formState struct {
	pb        Playbook
	field     int
	modes     []Mode
	modeSel   int
	inputs    [fCount]textinput.Model // fLimit..fSkip used
	presetSel int
	comp      []string // completions of the limit
	compIdx   int
	compBase  string
}

func newInput(placeholder string) textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = placeholder
	ti.CharLimit = 4096
	ti.PlaceholderStyle = dimStyle
	ti.TextStyle = textStyle
	return ti
}

func newForm(pb Playbook, hasLint bool, last *HistoryEntry) *formState {
	f := &formState{pb: pb, modes: []Mode{ModeCheck, ModeCheckApply, ModeApply, ModeSyntax}}
	if hasLint {
		f.modes = append(f.modes, ModeLint)
	}
	f.inputs[fLimit] = newInput("all hosts of the play; e.g. web or web1,web2 or web:!web3 (tab completes)")
	f.inputs[fExtra] = newInput("key=value key2=value2, JSON or @file")
	f.inputs[fTags] = newInput("tags to run")
	f.inputs[fSkip] = newInput("tags to skip")
	if last != nil { // start from the last run of this playbook
		f.inputs[fLimit].SetValue(last.Limit)
		if !strings.Contains(last.Extra, "***") {
			f.inputs[fExtra].SetValue(last.Extra)
		}
		f.inputs[fTags].SetValue(last.Tags)
		f.inputs[fSkip].SetValue(last.SkipTags)
	}
	f.focus(fMode)
	return f
}

func (f *formState) mode() Mode { return f.modes[f.modeSel] }

func (f *formState) focus(i int) {
	f.field = (i + fCount) % fCount
	if f.field == fPresets && len(f.pb.Presets) == 0 {
		if i > fPresets || i < 0 {
			f.field = fMode
		} else {
			f.field = fSkip
		}
	}
	for k := fLimit; k <= fSkip; k++ {
		if k == f.field {
			f.inputs[k].Focus()
		} else {
			f.inputs[k].Blur()
		}
	}
	f.comp = nil
}

func (f *formState) applyPreset() {
	p := f.pb.Presets[f.presetSel]
	f.inputs[fLimit].SetValue(p.Limit)
	f.inputs[fExtra].SetValue(strings.Join(p.Extra, " "))
	f.inputs[fTags].SetValue(p.Tags)
	f.inputs[fSkip].SetValue(p.SkipTags)
	for i, m := range f.modes {
		if (p.Check && m == ModeCheck) || (!p.Check && m == ModeCheckApply) {
			f.modeSel = i
		}
	}
}

func (f *formState) target(inv string) Target {
	return Target{Playbook: f.pb.Path, Inventory: inv, Limit: strings.TrimSpace(f.inputs[fLimit].Value()),
		Extra: strings.TrimSpace(f.inputs[fExtra].Value()), Tags: strings.TrimSpace(f.inputs[fTags].Value()),
		SkipTags: strings.TrimSpace(f.inputs[fSkip].Value())}
}

// complete cycles the limit through the inventory names that start with its last part.
func (f *formState) complete(inv Inventory) {
	in := &f.inputs[fLimit]
	if f.comp == nil {
		f.compBase, f.comp = inv.Complete(in.Value())
		f.compIdx = -1
		if len(f.comp) == 0 {
			f.comp = nil
			return
		}
	}
	f.compIdx = (f.compIdx + 1) % len(f.comp)
	in.SetValue(f.compBase + f.comp[f.compIdx])
	in.CursorEnd()
}

// ---- model ----

type model struct {
	root, rootSource string
	logDir           string
	invArg, invSrc   string
	width, height    int
	screen           screen

	pbs      []Playbook
	errs     []error
	fp       string
	inv      Inventory
	invErr   error
	invReady bool
	history  []HistoryEntry
	hasLint  bool
	ansible  string
	loading  bool
	status   string

	cursor, offset int
	form           *formState

	run  *runState
	spin spinner.Model

	leftW, detailH int
	runSplitW      int
	drag           dragKind
}

func newModel(root, rootSource, logDir, inv, invSrc string) model {
	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	sp.Style = lipgloss.NewStyle().Foreground(cFocus)
	return model{root: root, rootSource: rootSource, logDir: logDir, invArg: inv, invSrc: invSrc, spin: sp,
		loading: true, status: "reading the inventory…", width: 120, height: 32, hasLint: HasLint(),
		history: ReadHistory(logDir)}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(m.discoverCmd(), m.inventoryCmd(), m.infoCmd(), m.spin.Tick, tickRescan())
}

func tickRescan() tea.Cmd {
	return tea.Tick(rescanEvery, func(time.Time) tea.Msg { return rescanTickMsg{} })
}

func (m model) discoverCmd() tea.Cmd {
	root := m.root
	return func() tea.Msg {
		pbs, errs := Discover(root)
		return discoveredMsg{pbs, errs}
	}
}

func (m model) inventoryCmd() tea.Cmd {
	root, inv := m.root, m.invArg
	return func() tea.Msg {
		i, err := LoadInventory(context.Background(), root, inv)
		return inventoryMsg{i, err}
	}
}

func (m model) infoCmd() tea.Cmd {
	root := m.root
	return func() tea.Msg { return infoMsg{AnsibleVersion(context.Background(), root)} }
}

func (m *model) clampCursor() {
	m.cursor = clamp(m.cursor, 0, len(m.pbs)-1)
	if len(m.pbs) == 0 {
		m.cursor = 0
	}
}

func (m model) current() (Playbook, bool) {
	if len(m.pbs) == 0 {
		return Playbook{}, false
	}
	return m.pbs[m.cursor], true
}

// ---- update ----

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.run != nil {
			m.run.resize(m.width, m.height)
		}
		return m, nil
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	case rescanTickMsg:
		return m, tea.Batch(m.discoverCmd(), tickRescan())
	case discoveredMsg:
		m.errs = msg.errs
		if fp := Fingerprint(msg.pbs); fp != m.fp {
			sel := ""
			if p, ok := m.current(); ok {
				sel = p.Path
			}
			m.fp, m.pbs = fp, msg.pbs
			for i, p := range m.pbs {
				if p.Path == sel {
					m.cursor = i
				}
			}
			m.clampCursor()
		}
		return m, nil
	case inventoryMsg:
		m.loading, m.invReady = false, true
		m.inv, m.invErr = msg.inv, msg.err
		if msg.err != nil {
			m.status = "inventory failed: " + msg.err.Error()
		} else {
			m.status = "inventory read " + time.Now().Format("15:04:05")
		}
		return m, nil
	case infoMsg:
		m.ansible = msg.ansible
		return m, nil
	}

	if mm, ok := msg.(tea.MouseMsg); ok && m.screen != screenForm && m.handleMouseLayout(mm) {
		return m, nil
	}
	if k, ok := msg.(tea.KeyMsg); ok && m.screen != screenForm && !(m.run != nil && m.run.awaitConfirm) &&
		m.handleKeyLayout(k.String()) {
		return m, nil
	}
	switch m.screen {
	case screenForm:
		return m.updateForm(msg)
	case screenRun:
		return m.updateRun(msg)
	}
	return m.updateList(msg)
}

func (m model) updateList(msg tea.Msg) (tea.Model, tea.Cmd) {
	if mm, ok := msg.(tea.MouseMsg); ok {
		switch mm.Button {
		case tea.MouseButtonWheelUp:
			m.cursor--
		case tea.MouseButtonWheelDown:
			m.cursor++
		}
		m.clampCursor()
		return m, nil
	}
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch k.String() {
	case "q", "ctrl+c", "esc":
		return m, tea.Quit
	case "up", "k":
		m.cursor--
	case "down", "j":
		m.cursor++
	case "home", "g":
		m.cursor = 0
	case "end", "G":
		m.cursor = len(m.pbs) - 1
	case "pgup":
		m.cursor -= 10
	case "pgdown":
		m.cursor += 10
	case "r":
		m.loading, m.status = true, "reading the inventory…"
		m.history = ReadHistory(m.logDir)
		return m, tea.Batch(m.inventoryCmd(), m.discoverCmd())
	case "enter", "right", "l":
		if p, ok := m.current(); ok {
			var last *HistoryEntry
			if h := historyFor(m.history, p.Path, 1); len(h) > 0 {
				last = &h[0]
			}
			m.form = newForm(p, m.hasLint, last)
			m.screen = screenForm
			return m, textinput.Blink
		}
	}
	m.clampCursor()
	return m, nil
}

func (m model) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	f := m.form
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		if f.field >= fLimit && f.field <= fSkip {
			var cmd tea.Cmd
			f.inputs[f.field], cmd = f.inputs[f.field].Update(msg)
			return m, cmd
		}
		return m, nil
	}
	switch k.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.screen, m.form = screenList, nil
		return m, nil
	case "down", "shift+down":
		f.focus(f.field + 1)
		return m, nil
	case "up", "shift+up":
		f.focus(f.field - 1)
		return m, nil
	case "shift+tab":
		f.focus(f.field - 1)
		return m, nil
	case "tab":
		if f.field == fLimit && m.invReady && m.invErr == nil {
			f.complete(m.inv)
			if f.comp != nil {
				return m, nil
			}
		}
		f.focus(f.field + 1)
		return m, nil
	case "enter":
		if f.field == fPresets {
			f.applyPreset()
			f.focus(fMode)
			return m, nil
		}
		return m.startRun()
	}
	switch f.field {
	case fMode:
		switch k.String() {
		case "left", "h":
			f.modeSel = (f.modeSel - 1 + len(f.modes)) % len(f.modes)
		case "right", "l", " ":
			f.modeSel = (f.modeSel + 1) % len(f.modes)
		}
		return m, nil
	case fPresets:
		switch k.String() {
		case "left", "h":
			f.presetSel = (f.presetSel - 1 + len(f.pb.Presets)) % len(f.pb.Presets)
		case "right", "l", " ":
			f.presetSel = (f.presetSel + 1) % len(f.pb.Presets)
		}
		return m, nil
	}
	f.comp = nil
	var cmd tea.Cmd
	f.inputs[f.field], cmd = f.inputs[f.field].Update(msg)
	return m, cmd
}

func (m model) startRun() (tea.Model, tea.Cmd) {
	f := m.form
	rs, err := newRunState(m.root, m.logDir, f.target(m.invArg), f.mode(), m.width, m.height)
	if err != nil {
		m.status = "cannot start: " + err.Error()
		return m, nil
	}
	rs.splitW = m.runSplitW
	rs.resize(m.width, m.height)
	m.run, m.screen = rs, screenRun
	return m, tea.Batch(rs.startNext(), m.spin.Tick)
}

func (m model) updateRun(msg tea.Msg) (tea.Model, tea.Cmd) {
	rs := m.run
	switch msg := msg.(type) {
	case lineMsg:
		return m, rs.onLine(string(msg))
	case stageDoneMsg:
		return m, rs.finishStage(msg.err)
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			if rs.finished {
				return m, tea.Quit
			}
			if rs.awaitConfirm {
				return m, rs.confirm(false)
			}
			rs.interrupt()
			return m, nil
		case "y":
			if rs.awaitConfirm {
				return m, rs.confirm(true)
			}
		case "n", "esc":
			if rs.awaitConfirm {
				return m, rs.confirm(false)
			}
		case "q":
			if rs.finished {
				rs.close()
				return m, tea.Quit
			}
		}
		if rs.finished && (msg.String() == "enter" || msg.String() == "esc") {
			rs.close()
			m.run = nil
			m.history = ReadHistory(m.logDir)
			m.screen = screenForm // back to the form, to run the next mode with the same fields
			return m, textinput.Blink
		}
		return m, rs.scroll(msg)
	case tea.MouseMsg:
		return m, rs.scroll(msg)
	}
	return m, nil
}

// ---- views ----

func (m model) View() string {
	if m.screen == screenRun && m.run != nil {
		return m.run.view(m.width, m.spin.View())
	}
	return m.viewMain()
}

func (m model) header() string {
	left := headerStyle.Render("▶ ansible-menu "+version) + dimStyle.Render("  "+shortHome(m.root)+"  ("+m.rootSource+")")
	st := m.status
	if m.loading {
		st = m.spin.View() + " " + st
	}
	inv := "inventory " + dash(m.invArg) + " (" + m.invSrc + ")"
	if m.invReady && m.invErr == nil {
		inv += fmt.Sprintf(" %d hosts, %d groups", len(m.inv.Hosts), len(m.inv.GroupNames()))
	}
	right := dimStyle.Render(st) + "  " + textStyle.Render(inv)
	return fitHeader(left, right, m.width)
}

// fitHeader puts left and right on one line of width cells, cutting left first, then right.
func fitHeader(left, right string, width int) string {
	if lw, rw := ansi.StringWidth(left), ansi.StringWidth(right); lw+rw+1 > width {
		left = ansi.Truncate(left, max(min(lw, 24), width-rw-1), "…")
		if ansi.StringWidth(left)+rw+1 > width {
			right = ansi.Truncate(right, max(0, width-ansi.StringWidth(left)-1), "…")
		}
	}
	gap := max(1, width-ansi.StringWidth(left)-ansi.StringWidth(right))
	return left + strings.Repeat(" ", gap) + right
}

// lastRun is the newest history entry of a playbook.
func (m model) lastRun(path string) *HistoryEntry {
	if h := historyFor(m.history, path, 1); len(h) > 0 {
		return &h[0]
	}
	return nil
}

func resultIcon(e *HistoryEntry) string {
	switch {
	case e == nil:
		return dimStyle.Render("·")
	case e.Result == "ok" && e.Mode != "check+apply" && e.Mode != "apply":
		return okStyle.Render("○") // checked, not applied
	case e.Result == "ok":
		return okStyle.Render("●")
	case e.Result == "cancelled":
		return dimStyle.Render("–")
	}
	return errStyle.Render("✗")
}

func (m model) playbookLine(p Playbook, w int, selected bool) string {
	last := m.lastRun(p.Path)
	when := ""
	if last != nil {
		when = localTime(last.Time)
	}
	name := p.Path
	nameW := max(1, w-5-ansi.StringWidth(when))
	if ansi.StringWidth(name) > nameW {
		name = ansi.Truncate(name, nameW, "…")
	}
	name += strings.Repeat(" ", nameW-ansi.StringWidth(name))
	if selected {
		return selStyle.Render(" " + ansi.Strip(resultIcon(last)) + " " + name + " " + when + " ")
	}
	return " " + resultIcon(last) + " " + textStyle.Render(name) + " " + dimStyle.Render(when) + " "
}

func (m model) viewMain() string {
	w := m.width
	leftW, detailH, bodyH := m.mainLayout()
	rightW := w - leftW
	lowH := bodyH - detailH

	innerH := bodyH - 2
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+innerH {
		m.offset = m.cursor - innerH + 1
	}
	var lb strings.Builder
	for i := m.offset; i < len(m.pbs) && i < m.offset+innerH; i++ {
		lb.WriteString(m.playbookLine(m.pbs[i], leftW-2, i == m.cursor) + "\n")
	}
	if len(m.pbs) == 0 {
		lb.WriteString(dimStyle.Render(" no playbooks in the repo top or " + PlaybookDir + "/"))
	}
	left := panel(fmt.Sprintf("Playbooks %d/%d", min(m.cursor+1, len(m.pbs)), len(m.pbs)), lb.String(), leftW, bodyH,
		m.screen == screenList || m.drag == dragListSplit)

	var details, low string
	if m.screen == screenForm && m.form != nil {
		details = panel("Run "+m.form.pb.Path, m.formView(rightW-2), rightW, detailH, true)
		low = panel("Playbook", m.detailsView(rightW-2, false), rightW, lowH, false)
	} else {
		details = panel("Details", m.detailsView(rightW-2, true), rightW, detailH, m.drag == dragDetailSplit)
		low = panel("History", m.historyView(), rightW, lowH, m.drag == dragDetailSplit)
	}
	body := lipgloss.JoinHorizontal(lipgloss.Top, left, lipgloss.JoinVertical(lipgloss.Left, details, low))
	var foot string
	if m.screen == screenForm {
		foot = keys("↑↓", "field", "←→", "mode / preset", "tab", "complete limit", "enter", "start", "esc", "back")
	} else {
		foot = keys("↑↓", "select", "enter", "run…", "r", "reload inventory", "drag borders < > { } =", "resize", "q", "quit")
	}
	return m.header() + "\n" + body + "\n" + foot
}

func (m model) detailsView(w int, withPresets bool) string {
	p, ok := m.current()
	if m.screen == screenForm && m.form != nil {
		p, ok = m.form.pb, true
	}
	if !ok {
		var b strings.Builder
		for _, e := range m.errs {
			b.WriteString(errStyle.Render(" ✗ "+e.Error()) + "\n")
		}
		return b.String()
	}
	var b strings.Builder
	row := func(k, v string) { b.WriteString(labelStyle.Render(" "+k) + v + "\n") }
	row("playbook", accentStyle.Render(p.Path))
	for _, pl := range p.Plays {
		row("play", textStyle.Render(dash(pl.Name))+dimStyle.Render("  hosts: ")+cmdStyle.Render(pl.Hosts)+m.hostCount(pl.Hosts))
	}
	if len(p.Desc) > 0 {
		b.WriteString("\n")
		for _, l := range p.Desc {
			for _, wl := range strings.Split(ansi.Wrap(l, max(10, w-2), " "), "\n") {
				b.WriteString(" " + textStyle.Render(wl) + "\n")
			}
		}
	}
	if withPresets && len(p.Presets) > 0 {
		b.WriteString("\n" + dimStyle.Render(" presets (choose them in the run form):") + "\n")
		for _, pr := range p.Presets {
			b.WriteString(cmdStyle.Render("  "+pr.Args) + dimStyle.Render(noteSuffix(pr.Note)) + "\n")
		}
	}
	for _, e := range m.errs {
		b.WriteString("\n" + errStyle.Render(" ✗ "+e.Error()))
	}
	return b.String()
}

func noteSuffix(n string) string {
	if n == "" {
		return ""
	}
	return "  # " + n
}

// hostCount: "(5 hosts)" for a pattern the inventory resolves.
func (m model) hostCount(pattern string) string {
	if !m.invReady || m.invErr != nil || strings.HasPrefix(pattern, "import ") {
		return ""
	}
	hs, ok := m.inv.Match(pattern)
	if !ok {
		return ""
	}
	return dimStyle.Render(fmt.Sprintf("  (%d hosts)", len(hs)))
}

func (m model) historyView() string {
	p, ok := m.current()
	if !ok {
		return ""
	}
	h := historyFor(m.history, p.Path, 50)
	if len(h) == 0 {
		return dimStyle.Render(" no runs yet; logs and history go to " + shortHome(m.logDir))
	}
	var b strings.Builder
	for i := range h {
		e := &h[i]
		res := okStyle.Render(fmt.Sprintf("%-9s", e.Result))
		switch e.Result {
		case "failed", "aborted":
			res = errStyle.Render(fmt.Sprintf("%-9s", e.Result))
		case "cancelled":
			res = dimStyle.Render(fmt.Sprintf("%-9s", e.Result))
		}
		hosts := ""
		if e.Hosts > 0 {
			hosts = fmt.Sprintf("%d hosts %d changed", e.Hosts, e.Changed)
			if e.Failed+e.Unreachable > 0 {
				hosts += errStyle.Render(fmt.Sprintf(" %d failed %d unreachable", e.Failed, e.Unreachable))
			}
		}
		opts := strings.TrimSpace(strings.Join(nonEmpty("-l "+e.Limit, "-e "+e.Extra, "-t "+e.Tags, "--skip-tags "+e.SkipTags), " "))
		b.WriteString(fmt.Sprintf(" %s %s %s %s %s %s\n", resultIcon(e), dimStyle.Render(fmt.Sprintf("%-16s", localTime(e.Time))),
			textStyle.Render(fmt.Sprintf("%-11s", e.Mode)), res, dimStyle.Render(fmt.Sprintf("%-7s", e.Duration)), textStyle.Render(hosts)+dimStyle.Render("  "+opts)))
	}
	return b.String()
}

// nonEmpty keeps "-x value" items whose value is set.
func nonEmpty(items ...string) []string {
	var out []string
	for _, it := range items {
		if i := strings.LastIndex(it, " "); i >= 0 && strings.TrimSpace(it[i+1:]) != "" {
			out = append(out, it)
		}
	}
	return out
}

func (m model) formView(w int) string {
	f := m.form
	var b strings.Builder
	field := func(i int, label, value string) {
		l := labelStyle.Render(" " + label)
		if f.field == i {
			l = lipgloss.NewStyle().Foreground(cFocus).Bold(true).Width(11).Render("▸" + label)
		}
		b.WriteString(l + value + "\n")
	}
	var modes []string
	for i, md := range f.modes {
		s := " " + md.String() + " "
		if i == f.modeSel {
			if f.field == fMode {
				s = selStyle.Render(s)
			} else {
				s = accentStyle.Render(s)
			}
		} else {
			s = dimStyle.Render(s)
		}
		modes = append(modes, s)
	}
	field(fMode, "mode", strings.Join(modes, ""))
	b.WriteString(labelStyle.Render("") + dimStyle.Render(" "+modeLabels[f.mode()]) + "\n")
	for _, it := range []struct {
		i    int
		name string
	}{{fLimit, "limit"}, {fExtra, "-e"}, {fTags, "tags"}, {fSkip, "skip-tags"}} {
		in := f.inputs[it.i]
		in.Width = max(10, w-13)
		v := in.View()
		if it.i == fExtra && f.field != fExtra {
			v = textStyle.Render(RedactExtraVars(in.Value()))
			if in.Value() == "" {
				v = dimStyle.Render(in.Placeholder)
			}
		}
		field(it.i, it.name, v)
		if it.i == fLimit {
			b.WriteString(labelStyle.Render("") + m.limitPreview() + "\n")
		}
	}
	if len(f.pb.Presets) > 0 {
		p := f.pb.Presets[f.presetSel]
		v := fmt.Sprintf("%d/%d  ", f.presetSel+1, len(f.pb.Presets))
		line := cmdStyle.Render(p.Args) + dimStyle.Render(noteSuffix(p.Note))
		if f.field == fPresets {
			line += warnStyle.Render("  ←→ choose, enter fills the fields")
		}
		field(fPresets, "preset", dimStyle.Render(v)+line)
	}
	t := f.target(m.invArg)
	b.WriteString("\n" + dimStyle.Render(" command:") + "\n")
	var cmd string
	switch f.mode() {
	case ModeLint:
		cmd = "ansible-lint " + shellJoin([]string{t.Playbook})
	case ModeSyntax:
		cmd = "ansible-playbook " + shellJoin(RedactArgs(t.PlaybookArgs("--syntax-check")))
	case ModeApply:
		cmd = "ansible-playbook " + shellJoin(RedactArgs(t.PlaybookArgs("--diff")))
	default:
		cmd = "ansible-playbook " + shellJoin(RedactArgs(t.PlaybookArgs("--check", "--diff")))
		if f.mode() == ModeCheckApply {
			cmd += "\nthen, after y: ansible-playbook " + shellJoin(RedactArgs(t.PlaybookArgs("--diff")))
		}
	}
	for _, l := range strings.Split(cmd, "\n") {
		for _, wl := range strings.Split(ansi.Wrap(l, max(10, w-3), " "), "\n") {
			b.WriteString("  " + cmdStyle.Render(wl) + "\n")
		}
	}
	if f.mode().Changes() {
		b.WriteString("\n" + warnStyle.Render(" changes the hosts only after you press y"))
	}
	return b.String()
}

// limitPreview: the hosts the limit selects within the playbook's hosts, when the inventory resolves both.
func (m model) limitPreview() string {
	f := m.form
	if !m.invReady {
		return dimStyle.Render(" " + m.spin.View() + " reading the inventory…")
	}
	if m.invErr != nil {
		return errStyle.Render(" inventory: " + m.invErr.Error())
	}
	if f.comp != nil && len(f.comp) > 1 {
		return dimStyle.Render(fmt.Sprintf(" %d matches: %s", len(f.comp), strings.Join(f.comp[:min(8, len(f.comp))], " ")))
	}
	limit := strings.TrimSpace(f.inputs[fLimit].Value())
	lim, ok := m.inv.Match(limit)
	if !ok {
		return dimStyle.Render(" pattern: the hosts stage shows what it selects")
	}
	sel := map[string]bool{}
	resolved := true
	for _, pl := range f.pb.Plays {
		if strings.HasPrefix(pl.Hosts, "import ") || strings.Contains(pl.Hosts, "{{") {
			resolved = false
			continue
		}
		hs, ok := m.inv.Match(pl.Hosts)
		if !ok {
			resolved = false
			continue
		}
		for _, h := range hs {
			sel[h] = true
		}
	}
	var hosts []string
	for _, h := range lim {
		if sel[h] || !resolved {
			hosts = append(hosts, h)
		}
	}
	sort.Strings(hosts)
	if len(hosts) == 0 {
		return errStyle.Render(" no host of the playbook matches this limit")
	}
	s := fmt.Sprintf(" %d hosts: %s", len(hosts), strings.Join(hosts[:min(12, len(hosts))], " "))
	if len(hosts) > 12 {
		s += " …"
	}
	if !resolved {
		s += " (not all plays resolved)"
	}
	return dimStyle.Render(s)
}
