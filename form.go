package main

// The run form: mode, hosts (picked from a list or typed as a pattern), extra vars, tags, a preset, and a Start button.
// enter never starts a run by itself: it moves on, and Start opens a confirmation that shows what will run where; only
// y there starts it. A mode that changes hosts asks y once more before the apply stage.

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	fMode = iota
	fLimit
	fExtra
	fTags
	fSkip
	fPresets
	fStart
	fCount
)

type formState struct {
	pb        Playbook
	field     int
	modes     []Mode
	modeSel   int
	inputs    [fCount]textinput.Model // fLimit..fSkip used
	presetSel int
	picker    *hostPicker
	confirm   bool
	notice    string // one-line message under the form (e.g. why Start did nothing)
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
	f.inputs[fLimit] = newInput("empty = every host of the playbook · enter: pick from a list · or type a pattern")
	f.inputs[fExtra] = newInput("key=value key2=value2, JSON or @file")
	f.inputs[fTags] = newInput("only tasks with these tags")
	f.inputs[fSkip] = newInput("skip tasks with these tags")
	if last != nil { // start from the last run of this playbook (the mode always starts at check)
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

// focus moves to field i; the preset line is skipped when the playbook has none.
func (f *formState) focus(i int) {
	from := f.field
	f.field = (i + fCount) % fCount
	if f.field == fPresets && len(f.pb.Presets) == 0 {
		if i < from {
			f.field = fSkip
		} else {
			f.field = fStart
		}
	}
	for k := fLimit; k <= fSkip; k++ {
		if k == f.field {
			f.inputs[k].Focus()
		} else {
			f.inputs[k].Blur()
		}
	}
	f.notice = ""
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

// ---- hosts of the playbook ----

// playbookScope returns the hosts the plays target; resolved is false when a play's pattern is not resolved here
// (an import, a template, a wildcard): then every inventory host is offered.
func (m model) playbookScope(pb Playbook) (hosts []string, resolved bool) {
	set := map[string]bool{}
	resolved = true
	for _, pl := range pb.Plays {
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
			set[h] = true
		}
	}
	if !resolved {
		return m.inv.Hosts, false
	}
	for h := range set {
		hosts = append(hosts, h)
	}
	naturalSort(hosts)
	return hosts, true
}

// runHosts: the hosts a run of the form would touch. ok is false when the limit is a pattern this tool does not
// resolve (the hosts stage of the run lists them).
func (m model) runHosts(f *formState) (hosts []string, ok bool) {
	scope, _ := m.playbookScope(f.pb)
	lim, ok := m.inv.Match(f.inputs[fLimit].Value())
	if !ok {
		return nil, false
	}
	in := map[string]bool{}
	for _, h := range scope {
		in[h] = true
	}
	for _, h := range lim {
		if in[h] {
			hosts = append(hosts, h)
		}
	}
	return hosts, true
}

func hostList(hosts []string, n int) string {
	s := strings.Join(hosts[:min(n, len(hosts))], " ")
	if len(hosts) > n {
		s += fmt.Sprintf(" … +%d", len(hosts)-n)
	}
	return s
}

// ---- host picker ----

type pickItem struct {
	name   string
	group  bool
	hosts  []string // group: its hosts within the playbook
	groups []string // host: its groups
}

type hostPicker struct {
	items  []pickItem
	sel    map[string]bool
	cursor int
	offset int
	filter textinput.Model
	note   string
}

func (m model) newPicker(f *formState) *hostPicker {
	scope, _ := m.playbookScope(f.pb)
	inScope := map[string]bool{}
	for _, h := range scope {
		inScope[h] = true
	}
	hostGroups := map[string][]string{}
	var items []pickItem
	for _, g := range m.inv.GroupNames() {
		var hs []string
		for _, h := range m.inv.Groups[g] {
			if inScope[h] {
				hs = append(hs, h)
				hostGroups[h] = append(hostGroups[h], g)
			}
		}
		if len(hs) > 0 {
			items = append(items, pickItem{name: g, group: true, hosts: hs})
		}
	}
	for _, h := range scope {
		items = append(items, pickItem{name: h, hosts: []string{h}, groups: hostGroups[h]})
	}
	p := &hostPicker{items: items, sel: map[string]bool{}, filter: newInput("type to filter")}
	p.filter.Focus()
	// keep the current limit when it is a plain list of these names
	cur := strings.TrimSpace(f.inputs[fLimit].Value())
	if cur != "" {
		known := map[string]bool{}
		for _, it := range items {
			known[it.name] = true
		}
		for _, n := range strings.FieldsFunc(cur, func(r rune) bool { return r == ',' || r == ':' }) {
			if !known[n] {
				p.sel = map[string]bool{}
				p.note = "the current limit is a pattern (" + cur + "): choosing here replaces it"
				break
			}
			p.sel[n] = true
		}
	}
	return p
}

func (p *hostPicker) visible() []int {
	q := strings.ToLower(strings.TrimSpace(p.filter.Value()))
	var out []int
	for i, it := range p.items {
		if q == "" || strings.Contains(strings.ToLower(it.name), q) {
			out = append(out, i)
		}
	}
	return out
}

// covered: hosts that a selected group already includes.
func (p *hostPicker) covered() map[string]bool {
	c := map[string]bool{}
	for _, it := range p.items {
		if it.group && p.sel[it.name] {
			for _, h := range it.hosts {
				c[h] = true
			}
		}
	}
	return c
}

// limit: selected groups, then selected hosts that no selected group holds; empty = every host.
func (p *hostPicker) limit() string {
	cov := p.covered()
	var parts []string
	for _, it := range p.items {
		if p.sel[it.name] && (it.group || !cov[it.name]) {
			parts = append(parts, it.name)
		}
	}
	return strings.Join(parts, ",")
}

func (p *hostPicker) selectedHosts() []string {
	set := p.covered()
	for _, it := range p.items {
		if !it.group && p.sel[it.name] {
			set[it.name] = true
		}
	}
	var out []string
	for h := range set {
		out = append(out, h)
	}
	naturalSort(out)
	return out
}

func (p *hostPicker) update(msg tea.KeyMsg) {
	vis := p.visible()
	switch msg.String() {
	case "up":
		p.cursor--
	case "down":
		p.cursor++
	case "pgup":
		p.cursor -= 10
	case "pgdown":
		p.cursor += 10
	case "home":
		p.cursor = 0
	case "end":
		p.cursor = len(vis) - 1
	case " ":
		if len(vis) > 0 {
			n := p.items[vis[clamp(p.cursor, 0, len(vis)-1)]].name
			p.sel[n] = !p.sel[n]
		}
	case "ctrl+a": // every shown item, or none if all are on
		all := true
		for _, i := range vis {
			all = all && p.sel[p.items[i].name]
		}
		for _, i := range vis {
			p.sel[p.items[i].name] = !all
		}
	case "ctrl+x":
		p.sel = map[string]bool{}
	default:
		p.filter, _ = p.filter.Update(msg)
		p.cursor = 0
	}
	p.cursor = clamp(p.cursor, 0, max(0, len(p.visible())-1))
}

func (p *hostPicker) view(w, h int) string {
	var b strings.Builder
	sel := p.selectedHosts()
	b.WriteString(labelStyle.Render(" filter") + p.filter.View() + "\n")
	if len(sel) == 0 {
		b.WriteString(labelStyle.Render(" selected") + warnStyle.Render("nothing: the run goes to every host of the playbook") + "\n")
	} else {
		b.WriteString(labelStyle.Render(" selected") + okStyle.Render(fmt.Sprintf("%d hosts: ", len(sel))) + textStyle.Render(hostList(sel, 10)) + "\n")
	}
	if p.note != "" {
		b.WriteString(warnStyle.Render(" "+p.note) + "\n")
	}
	b.WriteString("\n")
	vis := p.visible()
	rows := max(1, h-strings.Count(b.String(), "\n"))
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+rows {
		p.offset = p.cursor - rows + 1
	}
	cov := p.covered()
	nameW := 0
	for _, it := range p.items {
		nameW = max(nameW, ansi.StringWidth(it.name))
	}
	nameW = min(nameW, max(10, w/2))
	for k := p.offset; k < len(vis) && k < p.offset+rows; k++ {
		it := p.items[vis[k]]
		box := "[ ]"
		switch {
		case p.sel[it.name]:
			box = "[x]"
		case !it.group && cov[it.name]:
			box = "[·]"
		}
		name := ansi.Truncate(it.name, nameW, "…")
		name += strings.Repeat(" ", nameW-ansi.StringWidth(name))
		info := "in " + strings.Join(it.groups, ", ")
		if it.group {
			info = "group, " + plural(len(it.hosts), "host")
		} else if len(it.groups) == 0 {
			info = "no group"
		}
		if k == p.cursor {
			b.WriteString(selStyle.Render(" "+box+" "+name+"  "+info+" ") + "\n")
			continue
		}
		bs := dimStyle.Render(box)
		switch box {
		case "[x]":
			bs = okStyle.Render(box)
		case "[·]":
			bs = dimStyle.Foreground(cOK).Render(box)
		}
		ns := textStyle.Render(name)
		if it.group {
			ns = accentStyle.Render(name)
		}
		b.WriteString(" " + bs + " " + ns + "  " + dimStyle.Render(info) + "\n")
	}
	if len(vis) == 0 {
		b.WriteString(dimStyle.Render(" nothing matches the filter"))
	}
	return b.String()
}

// ---- update ----

func (m model) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	f := m.form
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		if f.field >= fLimit && f.field <= fSkip && f.picker == nil && !f.confirm {
			var cmd tea.Cmd
			f.inputs[f.field], cmd = f.inputs[f.field].Update(msg)
			return m, cmd
		}
		return m, nil
	}
	if k.String() == "ctrl+c" {
		return m, tea.Quit
	}

	if f.confirm {
		switch k.String() {
		case "y", "Y":
			f.confirm = false
			return m.startRun()
		case "n", "N", "esc", "q":
			f.confirm = false
			f.notice = "not started"
		}
		return m, nil
	}

	if p := f.picker; p != nil {
		switch k.String() {
		case "enter":
			f.inputs[fLimit].SetValue(p.limit())
			f.inputs[fLimit].CursorEnd()
			f.picker = nil
			f.focus(fStart)
		case "esc":
			f.picker = nil
		default:
			p.update(k)
		}
		return m, nil
	}

	switch k.String() {
	case "esc":
		m.screen, m.form = screenList, nil
		return m, nil
	case "down", "tab":
		f.focus(f.field + 1)
		return m, nil
	case "up", "shift+tab":
		f.focus(f.field - 1)
		return m, nil
	}
	switch f.field {
	case fMode:
		switch k.String() {
		case "left", "h":
			f.modeSel = (f.modeSel - 1 + len(f.modes)) % len(f.modes)
		case "right", "l", " ":
			f.modeSel = (f.modeSel + 1) % len(f.modes)
		case "enter":
			f.focus(fLimit)
		}
		return m, nil
	case fLimit:
		if k.String() == "enter" {
			if !m.invReady || m.invErr != nil {
				f.notice = "the inventory is not read yet (or failed): type the limit by hand"
				return m, nil
			}
			f.picker = m.newPicker(f)
			return m, nil
		}
	case fExtra, fTags, fSkip:
		if k.String() == "enter" {
			f.focus(fStart)
			return m, nil
		}
	case fPresets:
		switch k.String() {
		case "left", "h":
			f.presetSel = (f.presetSel - 1 + len(f.pb.Presets)) % len(f.pb.Presets)
		case "right", "l", " ":
			f.presetSel = (f.presetSel + 1) % len(f.pb.Presets)
		case "enter":
			f.applyPreset()
			f.focus(fStart)
			f.notice = "preset filled in: check the fields, then Start"
		}
		return m, nil
	case fStart:
		if k.String() == "enter" || k.String() == " " {
			if hs, ok := m.runHosts(f); ok && len(hs) == 0 && m.invReady && m.invErr == nil && f.mode() != ModeLint && f.mode() != ModeSyntax {
				f.notice = "no host of the playbook matches the limit: nothing would run"
				return m, nil
			}
			f.confirm = true
		}
		return m, nil
	}
	var cmd tea.Cmd
	f.inputs[f.field], cmd = f.inputs[f.field].Update(msg)
	return m, cmd
}

// ---- view ----

func (m model) formTitle() string {
	f := m.form
	switch {
	case f.confirm:
		return "Start? " + f.pb.Path
	case f.picker != nil:
		return "Choose hosts: " + f.pb.Path
	}
	return "Run " + f.pb.Path
}

func (m model) formKeys() string {
	f := m.form
	switch {
	case f.confirm:
		return keys("y", "start", "n / esc", "back to the form")
	case f.picker != nil:
		return keys("type", "filter", "↑↓", "move", "space", "select", "ctrl+a", "all shown", "ctrl+x", "none", "enter", "done", "esc", "cancel")
	}
	common := []string{"↑↓ tab", "field", "esc", "back"}
	switch f.field {
	case fMode:
		return keys(append([]string{"←→ space", "change mode", "enter", "next"}, common...)...)
	case fLimit:
		return keys(append([]string{"enter", "pick hosts from a list", "type", "a pattern (web,db:!db3)"}, common...)...)
	case fPresets:
		return keys(append([]string{"←→", "choose preset", "enter", "fill the fields"}, common...)...)
	case fStart:
		return keys(append([]string{"enter", "review and start"}, common...)...)
	}
	return keys(append([]string{"type", "value", "enter", "to Start"}, common...)...)
}

func (m model) formView(w, h int) string {
	f := m.form
	if f.picker != nil {
		return f.picker.view(w, h)
	}
	if f.confirm {
		return m.confirmView(w)
	}
	var b strings.Builder
	label := func(i int, text string) string {
		if f.field == i {
			return lipgloss.NewStyle().Foreground(cFocus).Bold(true).Width(12).Render("▸" + text)
		}
		return labelStyle.Render(" " + text)
	}
	// mode: radio buttons
	var modes []string
	for i, md := range f.modes {
		mark, st := "( )", dimStyle
		if i == f.modeSel {
			mark, st = "(•)", accentStyle
			if f.mode().Changes() {
				st = warnStyle.Bold(true)
			}
		}
		modes = append(modes, st.Render(mark+" "+md.String()))
	}
	b.WriteString(label(fMode, "mode") + strings.Join(modes, "  ") + "\n")
	desc := dimStyle.Render(modeLabels[f.mode()])
	if f.mode().Changes() {
		desc = warnStyle.Render(modeLabels[f.mode()] + ": changes the hosts")
	}
	b.WriteString(labelStyle.Render("") + desc + "\n\n")

	// hosts
	in := f.inputs[fLimit]
	in.Width = max(10, w-14)
	b.WriteString(label(fLimit, "hosts") + in.View() + "\n")
	b.WriteString(labelStyle.Render("") + m.hostsPreview() + "\n\n")

	for _, it := range []struct {
		i    int
		name string
	}{{fExtra, "extra vars"}, {fTags, "tags"}, {fSkip, "skip tags"}} {
		in := f.inputs[it.i]
		in.Width = max(10, w-14)
		v := in.View()
		if it.i == fExtra && f.field != fExtra && in.Value() != "" {
			v = textStyle.Render(RedactExtraVars(in.Value()))
		}
		b.WriteString(label(it.i, it.name) + v + "\n")
	}
	if len(f.pb.Presets) > 0 {
		p := f.pb.Presets[f.presetSel]
		line := dimStyle.Render(fmt.Sprintf("%d/%d  ", f.presetSel+1, len(f.pb.Presets))) + cmdStyle.Render(p.Args) + dimStyle.Render(noteSuffix(p.Note))
		b.WriteString("\n" + label(fPresets, "preset") + line + "\n")
	}
	btn := " Start… "
	if f.field == fStart {
		b.WriteString("\n" + labelStyle.Render("") + keyStyle.Render("▶"+btn) + dimStyle.Render("  enter: review what will run, then y") + "\n")
	} else {
		b.WriteString("\n" + labelStyle.Render("") + dimStyle.Render("[▶"+btn+"]") + "\n")
	}
	if f.notice != "" {
		b.WriteString("\n" + warnStyle.Render(" "+f.notice) + "\n")
	}
	return b.String()
}

// hostsPreview: the hosts the run would touch.
func (m model) hostsPreview() string {
	f := m.form
	if !m.invReady {
		return dimStyle.Render(m.spin.View() + " reading the inventory…")
	}
	if m.invErr != nil {
		return errStyle.Render("inventory: " + m.invErr.Error())
	}
	hosts, ok := m.runHosts(f)
	if !ok {
		return dimStyle.Render("a pattern: the hosts stage of the run lists what it selects")
	}
	if len(hosts) == 0 {
		return errStyle.Render("no host of the playbook matches")
	}
	s := fmt.Sprintf("%d hosts: %s", len(hosts), hostList(hosts, 10))
	if strings.TrimSpace(f.inputs[fLimit].Value()) == "" {
		return warnStyle.Render("every host of the playbook, " + s)
	}
	return okStyle.Render(s)
}

func (m model) confirmView(w int) string {
	f := m.form
	t := f.target(m.invArg)
	var b strings.Builder
	row := func(k, v string) { b.WriteString(labelStyle.Render(" "+k) + v + "\n") }
	b.WriteString(accentStyle.Render(" Start this run?") + "\n\n")
	row("playbook", textStyle.Render(t.Playbook))
	md := accentStyle.Render(f.mode().String()) + dimStyle.Render("  "+modeLabels[f.mode()])
	if f.mode().Changes() {
		md = warnStyle.Bold(true).Render(f.mode().String()) + warnStyle.Render("  "+modeLabels[f.mode()])
	}
	row("mode", md)
	hosts, ok := m.runHosts(f)
	switch {
	case f.mode() == ModeLint || f.mode() == ModeSyntax:
		row("hosts", dimStyle.Render("none: does not connect to hosts"))
	case !m.invReady || m.invErr != nil || !ok:
		row("hosts", textStyle.Render(dash(t.Limit))+dimStyle.Render("  (the hosts stage lists them)"))
	case t.Limit == "":
		row("hosts", warnStyle.Render(fmt.Sprintf("ALL %d hosts of the playbook: %s", len(hosts), hostList(hosts, 8))))
	default:
		row("hosts", okStyle.Render(fmt.Sprintf("%d: %s", len(hosts), hostList(hosts, 8))))
	}
	if t.Extra != "" {
		row("extra vars", textStyle.Render(RedactExtraVars(t.Extra)))
	}
	if t.Tags != "" {
		row("tags", textStyle.Render(t.Tags))
	}
	if t.SkipTags != "" {
		row("skip tags", textStyle.Render(t.SkipTags))
	}
	b.WriteString("\n")
	var cmds []string
	switch f.mode() {
	case ModeLint:
		cmds = []string{"ansible-lint " + shellJoin([]string{t.Playbook})}
	case ModeSyntax:
		cmds = []string{"ansible-playbook " + shellJoin(RedactArgs(t.PlaybookArgs("--syntax-check")))}
	case ModeApply:
		cmds = []string{"after a second y: ansible-playbook " + shellJoin(RedactArgs(t.PlaybookArgs("--diff")))}
	case ModeCheck:
		cmds = []string{"ansible-playbook " + shellJoin(RedactArgs(t.PlaybookArgs("--check", "--diff")))}
	case ModeCheckApply:
		cmds = []string{"ansible-playbook " + shellJoin(RedactArgs(t.PlaybookArgs("--check", "--diff"))),
			"after a second y: ansible-playbook " + shellJoin(RedactArgs(t.PlaybookArgs("--diff")))}
	}
	for _, c := range cmds {
		for _, wl := range strings.Split(ansi.Wrap(c, max(10, w-3), " "), "\n") {
			b.WriteString("  " + cmdStyle.Render(wl) + "\n")
		}
	}
	b.WriteString("\n")
	switch f.mode() {
	case ModeCheckApply:
		b.WriteString(warnStyle.Render(" Runs the check first. The hosts change only if you press y again after reading it.") + "\n")
	case ModeApply:
		b.WriteString(errStyle.Render(" No check first: the hosts change right after the next y.") + "\n")
	default:
		b.WriteString(okStyle.Render(" Changes nothing on the hosts.") + "\n")
	}
	b.WriteString("\n " + keyStyle.Render("y") + keyDesc.Render("start") + keyStyle.Render("n") + keyDesc.Render("back to the form") + "\n")
	return b.String()
}

// plural: "1 host", "3 hosts".
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
