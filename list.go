package main

// --list: the playbooks as a plain table with their last run, coloured like the TUI when stdout is a terminal.

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

type listStyles struct {
	class  map[string]lipgloss.Style
	header lipgloss.Style
}

// newListStyles: auto colours only a terminal and honours $NO_COLOR / $CLICOLOR_FORCE; always colours a pipe too
// (e.g. for less -R); never prints plain text.
func newListStyles(out io.Writer, mode string) (listStyles, error) {
	r := lipgloss.NewRenderer(out)
	switch mode {
	case "auto":
	case "always":
		p := termenv.NewOutput(out, termenv.WithTTY(true)).ColorProfile()
		if p == termenv.Ascii {
			p = termenv.ANSI256
		}
		r.SetColorProfile(p)
	case "never":
		r.SetColorProfile(termenv.Ascii)
	default:
		return listStyles{}, fmt.Errorf("--color: want auto, always or never, got %q", mode)
	}
	return listStyles{
		class: map[string]lipgloss.Style{
			"ok":   r.NewStyle().Foreground(cOK),
			"warn": r.NewStyle().Foreground(cWarn),
			"err":  r.NewStyle().Foreground(cErr),
			"dim":  r.NewStyle().Foreground(cDim),
			"cmd":  r.NewStyle().Foreground(cCmd),
			"":     r.NewStyle().Foreground(cText),
		},
		header: r.NewStyle().Foreground(cAccent).Bold(true),
	}, nil
}

// cell pads first and colours after, so the ANSI codes do not break the columns.
func (s listStyles) cell(class, text string, width int) string {
	if width > 0 {
		if ansi.StringWidth(text) > width-1 {
			text = ansi.Truncate(text, width-1, "…")
		}
		text = fmt.Sprintf("%-*s", width, text)
	}
	return s.class[class].Render(text)
}

func printList(root, logDir string, st listStyles) {
	pbs, errs := Discover(root)
	writeList(os.Stdout, st, pbs, ReadHistory(logDir))
	for _, e := range errs {
		fmt.Fprintln(os.Stderr, st.cell("err", "error:", 0), e)
	}
}

var listWidths = []int{34, 22, 17, 12, 10}

func writeList(w io.Writer, st listStyles, pbs []Playbook, hist []HistoryEntry) {
	var h []string
	for i, name := range []string{"PLAYBOOK", "HOSTS", "LAST RUN", "MODE", "RESULT"} {
		h = append(h, fmt.Sprintf("%-*s", listWidths[i], name))
	}
	fmt.Fprintln(w, st.header.Render(strings.Join(h, " ")+" DESCRIPTION"))
	for _, p := range pbs {
		when, mode, res, cls := "—", "", "", "dim"
		if l := historyFor(hist, p.Path, 1); len(l) > 0 {
			when, mode, res = localTime(l[0].Time), l[0].Mode, l[0].Result
			switch res {
			case "ok":
				cls = "ok"
			case "cancelled":
				cls = "dim"
			default:
				cls = "err"
			}
		}
		desc := ""
		if len(p.Desc) > 0 {
			desc = p.Desc[0]
		}
		fmt.Fprintln(w, strings.Join([]string{
			st.cell("", p.Path, listWidths[0]),
			st.cell("cmd", p.HostsSummary(), listWidths[1]),
			st.cell("dim", when, listWidths[2]),
			st.cell("", mode, listWidths[3]),
			st.cell(cls, res, listWidths[4]),
			st.cell("dim", desc, 0),
		}, " "))
	}
}
