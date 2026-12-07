package main

// A run: stages of one mode, each a command whose output streams to the console and to a log file. A stage that
// changes hosts waits for y first.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type Mode int

const (
	ModeCheck Mode = iota
	ModeCheckApply
	ModeApply
	ModeSyntax
	ModeLint
)

var modeNames = map[Mode]string{
	ModeCheck:      "check",
	ModeCheckApply: "check+apply",
	ModeApply:      "apply",
	ModeSyntax:     "syntax",
	ModeLint:       "lint",
}

var modeLabels = map[Mode]string{
	ModeCheck:      "Check: --check --diff, changes nothing",
	ModeCheckApply: "Check, then apply after y",
	ModeApply:      "Apply after y (no check first)",
	ModeSyntax:     "Syntax check",
	ModeLint:       "ansible-lint",
}

func (m Mode) String() string { return modeNames[m] }

// Changes reports whether the mode can change hosts.
func (m Mode) Changes() bool { return m == ModeCheckApply || m == ModeApply }

type stageState int

const (
	stPending stageState = iota
	stRunning
	stOK
	stFail
	stSkip
)

type stage struct {
	name    string
	bin     string
	args    []string
	gate    bool // confirm with y before this stage
	recap   bool // a playbook run: read its PLAY RECAP
	state   stageState
	note    string
	started time.Time
	dur     time.Duration
	hosts   []Recap
}

type lineMsg string
type stageDoneMsg struct{ err error }

type runState struct {
	target       Target
	mode         Mode
	stages       []stage
	cur          int
	started      time.Time
	lines        []string
	vp           viewport.Model
	bar          progress.Model
	logFile      *os.File
	logPath      string
	logDir       string
	root         string
	ch           chan string
	done         chan error
	proc         *Proc
	recap        RecapReader
	interrupts   int
	awaitConfirm bool
	finished     bool
	failed       bool
	aborted      bool
	cancelled    bool
	follow       bool
	splitW       int
	width        int
	height       int
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func newRunState(root, logDir string, t Target, mode Mode, w, h int) (*runState, error) {
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		return nil, err
	}
	name := unsafeName.ReplaceAllString(strings.TrimSuffix(filepath.Base(t.Playbook), filepath.Ext(t.Playbook)), "_")
	// owner-only: --diff output can show secrets; a new file each time, never an existing one
	base := fmt.Sprintf("%s-%s-%s", time.Now().UTC().Format("20060102T150405Z"), name, mode)
	var f *os.File
	var logPath string
	for i := 1; ; i++ {
		logPath = filepath.Join(logDir, base+".log")
		if i > 1 {
			logPath = filepath.Join(logDir, fmt.Sprintf("%s-%d.log", base, i))
		}
		var err error
		if f, err = os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600); err == nil {
			break
		} else if !os.IsExist(err) || i >= 100 {
			return nil, err
		}
	}
	var st []stage
	pb := func(n string, gate, recap bool, mode ...string) stage {
		return stage{name: n, bin: "ansible-playbook", args: t.PlaybookArgs(mode...), gate: gate, recap: recap}
	}
	switch mode {
	case ModeLint:
		st = append(st, stage{name: "ansible-lint", bin: "ansible-lint", args: []string{t.Playbook}})
	case ModeSyntax:
		st = append(st, pb("syntax check", false, false, "--syntax-check"))
	default:
		st = append(st, pb("syntax check", false, false, "--syntax-check"), pb("hosts", false, false, "--list-hosts"))
		if mode == ModeCheck || mode == ModeCheckApply {
			st = append(st, pb("check --diff", false, true, "--check", "--diff"))
		}
		if mode.Changes() {
			st = append(st, pb("apply --diff", true, true, "--diff"))
		}
	}
	rs := &runState{target: t, mode: mode, stages: st, cur: -1, started: time.Now(), logFile: f, logPath: logPath,
		logDir: logDir, root: root, follow: true,
		bar: progress.New(progress.WithGradient("#7aa2f7", "#bb9af7"), progress.WithoutPercentage())}
	rs.vp = viewport.New(80, 10)
	rs.resize(w, h)
	fmt.Fprintf(f, "# %s, %s, %s %s in %s\n", versionString(), time.Now().Format(time.RFC3339), mode, t.Playbook, root)
	lg("main").Info("run started", "playbook", t.Playbook, "mode", mode.String(), "limit", t.Limit, "log", logPath)
	return rs, nil
}

func (rs *runState) leftW() int {
	if rs.splitW > 0 {
		return clamp(rs.splitW, minPanelW, rs.width-minPanelW)
	}
	return min(52, max(36, rs.width*34/100))
}

func (rs *runState) resize(w, h int) {
	rs.width, rs.height = w, h
	rs.vp.Width = max(20, w-rs.leftW()-2)
	rs.vp.Height = max(5, h-4)
	rs.bar.Width = max(10, rs.leftW()-6)
	rs.vp.MouseWheelEnabled = true
	rs.vp.MouseWheelDelta = 3
	rs.render()
}

func (rs *runState) render() {
	w := max(10, rs.vp.Width)
	wrapped := make([]string, 0, len(rs.lines))
	for _, l := range rs.lines {
		wrapped = append(wrapped, ansi.Wrap(l, w, " /,=-"))
	}
	rs.vp.SetContent(strings.Join(wrapped, "\n"))
	if rs.follow {
		rs.vp.GotoBottom()
	}
}

func (rs *runState) scroll(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "g", "home":
			rs.vp.GotoTop()
			rs.follow = false
			return nil
		case "G", "end":
			rs.vp.GotoBottom()
			rs.follow = true
			return nil
		case "f":
			rs.follow = !rs.follow
			if rs.follow {
				rs.vp.GotoBottom()
			}
			return nil
		case "ctrl+u":
			rs.vp.HalfViewUp()
		case "ctrl+d":
			rs.vp.HalfViewDown()
		case "up", "k", "down", "j", "pgup", "pgdown", "b", " ":
			var cmd tea.Cmd
			rs.vp, cmd = rs.vp.Update(msg)
			rs.follow = rs.vp.AtBottom()
			return cmd
		default:
			return nil
		}
		rs.follow = rs.vp.AtBottom()
		return nil
	case tea.MouseMsg:
		var cmd tea.Cmd
		rs.vp, cmd = rs.vp.Update(msg)
		rs.follow = rs.vp.AtBottom()
		return cmd
	}
	return nil
}

const maxConsoleLines = 20000

func (rs *runState) addLine(s string) {
	rs.lines = append(rs.lines, s)
	if len(rs.lines) > maxConsoleLines {
		rs.lines = rs.lines[len(rs.lines)-maxConsoleLines:]
	}
	fmt.Fprintln(rs.logFile, ansi.Strip(s))
	rs.render()
}

func cmdline(s stage) string {
	return s.bin + " " + shellJoin(RedactArgs(s.args))
}

// shellJoin quotes the words that need it, for display and copy-paste.
func shellJoin(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		if a == "" || strings.ContainsAny(a, " \t\n'\"\\$`!*?[]{}()<>|&;#~") {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		out[i] = a
	}
	return strings.Join(out, " ")
}

// startNext starts the next stage, stopping at a gate.
func (rs *runState) startNext() tea.Cmd {
	rs.cur++
	if rs.cur >= len(rs.stages) {
		rs.finish()
		return nil
	}
	s := &rs.stages[rs.cur]
	if s.gate {
		s.gate = false
		rs.awaitConfirm = true
		rs.addLine(warnStyle.Render("── this changes the hosts:"))
		rs.addLine(warnStyle.Render("   " + cmdline(*s)))
		if rs.mode == ModeCheckApply {
			rs.addLine(warnStyle.Render("── review the check above, press y to apply or n to cancel"))
		} else {
			rs.addLine(warnStyle.Render("── no check was run; press y to apply or n to cancel"))
		}
		return nil
	}
	return rs.start(s)
}

func (rs *runState) start(s *stage) tea.Cmd {
	s.state, s.started = stRunning, time.Now()
	rs.recap = RecapReader{}
	rs.addLine(cmdStyle.Render("$ " + cmdline(*s)))
	rs.ch = make(chan string, 256)
	rs.done = make(chan error, 1)
	p, err := Stream(rs.root, ansibleEnv(true), rs.ch, rs.done, s.bin, s.args...)
	if err != nil {
		close(rs.ch)
		rs.done <- err
	}
	rs.proc = p
	return rs.wait()
}

func (rs *runState) wait() tea.Cmd {
	ch, done := rs.ch, rs.done
	return func() tea.Msg {
		if l, ok := <-ch; ok {
			return lineMsg(l)
		}
		return stageDoneMsg{<-done}
	}
}

func (rs *runState) onLine(l string) tea.Cmd {
	if rs.cur >= 0 && rs.cur < len(rs.stages) && rs.stages[rs.cur].recap {
		rs.recap.Add(l)
	}
	rs.addLine(l)
	return rs.wait()
}

func (rs *runState) finishStage(err error) tea.Cmd {
	s := &rs.stages[rs.cur]
	s.dur = time.Since(s.started)
	rs.proc = nil
	if s.recap {
		s.hosts = rs.recap.Hosts
		hosts, changed, failed, unreach := Totals(s.hosts)
		s.note = fmt.Sprintf("%s, %d changed", plural(hosts, "host"), changed)
		if failed+unreach > 0 {
			s.note += fmt.Sprintf(", %d failed, %d unreachable", failed, unreach)
		}
	}
	if err != nil {
		s.state = stFail
		rs.failed = true
		why := explainExit(exitCode(err))
		if rs.interrupts > 0 {
			rs.aborted = true
			why = "aborted"
		}
		if s.bin == "ansible-lint" && exitCode(err) == 2 {
			why = "lint findings"
		}
		rs.addLine(errStyle.Render(fmt.Sprintf("✗ %s failed: %s (%v)", s.name, why, err)))
		if rs.mode == ModeCheckApply && strings.HasPrefix(s.name, "check") && !rs.aborted {
			rs.addLine(warnStyle.Render("── the check failed, nothing was applied. A task that needs an earlier change can fail in check mode:"))
			rs.addLine(warnStyle.Render("   read the error; if it is only that, run the mode \"Apply after y\""))
		}
		rs.cancelRemaining("previous stage failed")
		return nil
	}
	s.state = stOK
	rs.addLine(okStyle.Render(fmt.Sprintf("✓ %s  %s", s.name, s.dur.Round(time.Second))))
	return rs.startNext()
}

// confirm answers the y / n question.
func (rs *runState) confirm(yes bool) tea.Cmd {
	rs.awaitConfirm = false
	if yes {
		lg("main").Info("apply confirmed", "playbook", rs.target.Playbook, "limit", rs.target.Limit)
		return rs.start(&rs.stages[rs.cur])
	}
	rs.cancelled = true
	rs.addLine(warnStyle.Render("── cancelled, nothing applied"))
	rs.cur--
	rs.cancelRemaining("cancelled")
	return nil
}

// interrupt: the first Ctrl+C asks Ansible to stop (SIGINT, it ends the current task and prints the recap), the
// second kills the process group.
func (rs *runState) interrupt() {
	if rs.proc == nil {
		return
	}
	rs.interrupts++
	if rs.interrupts == 1 {
		rs.addLine(warnStyle.Render("── stopping: SIGINT sent, Ansible ends the current task (Ctrl+C again kills it)"))
		rs.proc.Interrupt()
		return
	}
	rs.addLine(errStyle.Render("── killing the process group"))
	rs.proc.Kill()
}

func (rs *runState) cancelRemaining(why string) {
	for i := rs.cur + 1; i < len(rs.stages); i++ {
		if rs.stages[i].state == stPending {
			rs.stages[i].state, rs.stages[i].note = stSkip, why
		}
	}
	rs.finish()
}

func (rs *runState) result() string {
	switch {
	case rs.aborted:
		return "aborted"
	case rs.failed:
		return "failed"
	case rs.cancelled:
		return "cancelled"
	}
	return "ok"
}

func (rs *runState) finish() {
	if rs.finished {
		return
	}
	rs.finished = true
	rs.cur = len(rs.stages)
	total := time.Since(rs.started).Round(time.Second)
	e := HistoryEntry{Time: rs.started, Playbook: rs.target.Playbook, Mode: rs.mode.String(), Limit: rs.target.Limit,
		Extra: RedactExtraVars(rs.target.Extra), Tags: rs.target.Tags, SkipTags: rs.target.SkipTags,
		Result: rs.result(), Duration: total.String(), Log: filepath.Base(rs.logPath)}
	for i := len(rs.stages) - 1; i >= 0; i-- { // the last playbook run that reached its recap
		if rs.stages[i].recap && len(rs.stages[i].hosts) > 0 {
			e.Hosts, e.Changed, e.Failed, e.Unreachable = Totals(rs.stages[i].hosts)
			break
		}
	}
	if err := AppendHistory(rs.logDir, e); err != nil {
		lg("main").Warn("history not written", "dir", rs.logDir, "err", err)
	}
	lg("main").Info("run finished", "playbook", e.Playbook, "mode", e.Mode, "result", e.Result, "duration", e.Duration,
		"hosts", e.Hosts, "changed", e.Changed, "failed", e.Failed, "unreachable", e.Unreachable)
	if rs.failed {
		rs.addLine(errStyle.Render(fmt.Sprintf("══ %s after %s, log: %s", strings.ToUpper(e.Result), total, shortHome(rs.logPath))))
		return
	}
	rs.addLine(okStyle.Render(fmt.Sprintf("══ %s in %s, log: %s", e.Result, total, shortHome(rs.logPath))))
}

func (rs *runState) close() {
	if rs.logFile != nil {
		rs.logFile.Close()
	}
}

func (rs *runState) progressRatio() float64 {
	done := 0
	for _, s := range rs.stages {
		if s.state == stOK || s.state == stSkip || s.state == stFail {
			done++
		}
	}
	if len(rs.stages) == 0 {
		return 1
	}
	return float64(done) / float64(len(rs.stages))
}

func (rs *runState) view(width int, spin string) string {
	lw := rs.leftW()
	bodyH := rs.height - 2
	var sb strings.Builder
	t := rs.target
	sb.WriteString(" " + accentStyle.Render(t.Playbook) + "\n")
	sb.WriteString(dimStyle.Render(" "+modeLabels[rs.mode]) + "\n")
	row := func(k, v string) {
		if v != "" {
			sb.WriteString(dimStyle.Render(fmt.Sprintf(" %-6s", k)) + textStyle.Render(v) + "\n")
		}
	}
	row("limit", dash(t.Limit))
	row("-e", RedactExtraVars(t.Extra))
	row("tags", t.Tags)
	row("skip", t.SkipTags)
	sb.WriteString("\n")
	for i, s := range rs.stages {
		icon := dimStyle.Render("○")
		extra := ""
		switch s.state {
		case stRunning:
			icon = spin
			extra = dimStyle.Render(" " + time.Since(s.started).Round(time.Second).String())
		case stOK:
			icon = okStyle.Render("✓")
			extra = dimStyle.Render(" " + s.dur.Round(time.Second).String())
		case stFail:
			icon = errStyle.Render("✗")
			extra = dimStyle.Render(" " + s.dur.Round(time.Second).String())
		case stSkip:
			icon = dimStyle.Render("–")
		}
		if s.note != "" {
			extra += dimStyle.Render(" " + s.note)
		}
		name := textStyle.Render(s.name)
		if rs.awaitConfirm && i == rs.cur {
			icon, name, extra = warnStyle.Render("?"), warnStyle.Render(s.name), warnStyle.Render(" press y / n")
		}
		sb.WriteString(fmt.Sprintf(" %s %s%s\n", icon, name, extra))
		for _, h := range s.hosts {
			sb.WriteString("     " + recapLine(h) + "\n")
		}
	}
	pct := int(rs.progressRatio() * 100)
	sb.WriteString("\n " + rs.bar.ViewAs(rs.progressRatio()) + "\n")
	sb.WriteString(dimStyle.Render(fmt.Sprintf(" %d%%  elapsed %s", pct, time.Since(rs.started).Round(time.Second))) + "\n")
	switch {
	case rs.finished && rs.failed:
		sb.WriteString("\n " + errStyle.Render("✗ "+rs.result()))
	case rs.finished && rs.cancelled:
		sb.WriteString("\n " + warnStyle.Render("– cancelled"))
	case rs.finished:
		sb.WriteString("\n " + okStyle.Render("✓ done"))
	}
	left := panel("Stages", sb.String(), lw, bodyH, rs.awaitConfirm)

	mode := "FOLLOW"
	if !rs.follow {
		mode = "PAUSED · G to follow"
	}
	title := fmt.Sprintf("Console %3.0f%% %s", rs.vp.ScrollPercent()*100, mode)
	right := panel(title, rs.vp.View(), width-lw, bodyH, !rs.awaitConfirm && !rs.finished)

	head := fitHeader(headerStyle.Render("▶ ansible-menu "+version), dimStyle.Render("log "+shortHome(rs.logPath)), width)
	var foot string
	switch {
	case rs.awaitConfirm:
		foot = keys("y", "apply", "n", "cancel", "↑↓ pgup pgdn wheel", "scroll", "g/G", "top/bottom", "f", "follow")
	case rs.finished:
		foot = keys("enter", "back", "↑↓ pgup pgdn wheel", "scroll", "g/G", "top/bottom", "< > =", "resize", "q", "quit")
	default:
		foot = keys("ctrl+c", "stop (twice: kill)", "↑↓ pgup pgdn wheel", "scroll", "g/G", "top/bottom", "f", "follow")
	}
	return head + "\n" + lipgloss.JoinHorizontal(lipgloss.Top, left, right) + "\n" + foot
}

// recapLine: host ok=… changed=… with the bad counts in colour.
func recapLine(h Recap) string {
	icon, st := okStyle.Render("●"), textStyle
	switch {
	case h.Failed > 0 || h.Unreachable > 0:
		icon = errStyle.Render("✗")
	case h.Changed > 0:
		icon = warnStyle.Render("●")
	}
	s := fmt.Sprintf("%s %s ", icon, st.Render(h.Host))
	s += dimStyle.Render(fmt.Sprintf("ok=%d ", h.OK))
	if h.Changed > 0 {
		s += warnStyle.Render(fmt.Sprintf("changed=%d ", h.Changed))
	}
	if h.Failed > 0 {
		s += errStyle.Render(fmt.Sprintf("failed=%d ", h.Failed))
	}
	if h.Unreachable > 0 {
		s += errStyle.Render(fmt.Sprintf("unreachable=%d ", h.Unreachable))
	}
	return s
}
