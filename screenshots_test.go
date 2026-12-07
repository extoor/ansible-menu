package main

// The README screenshots: docs/*.svg, drawn from the real views with made-up data.
//
//	make screenshots     (ANSIBLE_MENU_SCREENSHOTS=1 go test -run TestScreenshots .)
//
// Without the variable the test still renders every screen and checks that the SVG parses, into a temp dir.
// The run screen comes from a real run of the stages against a stub ansible-playbook (a shell script that prints
// canned output), so nothing needs Ansible or touches a host.

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

const shotW, shotH = 132, 34

const shotInventory = `{
  "_meta": {"hostvars": {}},
  "all": {"children": ["ungrouped", "web", "db", "lb", "prod", "staging"]},
  "web": {"hosts": ["web1.example.org", "web2.example.org", "web3.example.org"]},
  "db": {"hosts": ["db1.example.org", "db2.example.org"]},
  "lb": {"hosts": ["lb1.example.org"]},
  "prod": {"children": ["web", "db", "lb"]},
  "staging": {"hosts": ["stage1.example.org"]},
  "ungrouped": {"hosts": []}
}`

var shotPlaybooks = map[string]string{
	"site.yml": `# Everything: the base setup, then the web and the database servers.
- ansible.builtin.import_playbook: playbooks/bootstrap.yml
- ansible.builtin.import_playbook: playbooks/web.yml
`,
	"playbooks/bootstrap.yml": `# Base setup of every host: users and SSH keys, packages, time zone, sshd.
#
#   ansible-playbook -i inventory playbooks/bootstrap.yml --check --diff -l staging
#   ansible-playbook -i inventory playbooks/bootstrap.yml -t users
- name: Bootstrap
  hosts: all
  roles: [bootstrap]
`,
	"playbooks/upgrade.yml": `# Upgrade the packages, one host at a time; reboot when the kernel changed.
# A host that fails stops the run, the rest stay untouched.
#
#   ansible-playbook -i inventory playbooks/upgrade.yml --check --diff -l web       # what would change
#   ansible-playbook -i inventory playbooks/upgrade.yml -l web1.example.org
#   ansible-playbook -i inventory playbooks/upgrade.yml -l prod -e serial=2 -t apt
#
# Settings: upgrade_reboot, upgrade_hold (group_vars).
- name: Upgrade the packages
  hosts: prod
  serial: 1
  roles: [upgrade]
`,
	"playbooks/web.yml": `# nginx with the site config and TLS certificates.
- name: Web servers
  hosts: web
  roles: [nginx]
`,
	"playbooks/postgres.yml": `# PostgreSQL primary and replica, backups to S3.
- name: Database
  hosts: db
  roles: [postgres]
`,
}

// shotModel: the main screen of a made-up repository, ~/src/infra.
func shotModel(t *testing.T) model {
	t.Helper()
	inv, err := parseInventory([]byte(shotInventory))
	if err != nil {
		t.Fatal(err)
	}
	var pbs []Playbook
	for _, path := range []string{"playbooks/bootstrap.yml", "playbooks/postgres.yml", "playbooks/upgrade.yml",
		"playbooks/web.yml", "site.yml"} {
		pb, ok, err := parsePlaybook(path, []byte(shotPlaybooks[path]))
		if err != nil || !ok {
			t.Fatalf("%s: ok=%v err=%v", path, ok, err)
		}
		pbs = append(pbs, pb)
	}
	home, _ := os.UserHomeDir()
	m := newModel(filepath.Join(home, "src", "infra"), "--root", t.TempDir(), "inventory", "found in the repo")
	m.pbs, m.inv, m.invReady, m.loading, m.status = pbs, inv, true, false, ""
	m.width, m.height = shotW, shotH
	m.hasLint = true
	day := time.Now()
	at := func(daysAgo, h, min int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day()-daysAgo, h, min, 0, 0, time.Local)
	}
	m.history = []HistoryEntry{
		{Time: at(0, 10, 42), Playbook: "playbooks/upgrade.yml", Mode: "check+apply", Limit: "web", Result: "ok",
			Duration: "3m12s", Hosts: 3, Changed: 3},
		{Time: at(0, 10, 31), Playbook: "playbooks/upgrade.yml", Mode: "check", Limit: "web", Result: "ok",
			Duration: "1m4s", Hosts: 3, Changed: 3},
		{Time: at(1, 18, 5), Playbook: "playbooks/upgrade.yml", Mode: "check+apply", Limit: "db1.example.org",
			Result: "cancelled", Duration: "48s", Hosts: 1, Changed: 2},
		{Time: at(3, 9, 15), Playbook: "playbooks/upgrade.yml", Mode: "apply", Limit: "staging", Extra: "serial=2",
			Tags: "apt", Result: "failed", Duration: "2m40s", Hosts: 1, Failed: 1},
		{Time: at(0, 9, 50), Playbook: "playbooks/bootstrap.yml", Mode: "check", Result: "ok", Duration: "2m1s",
			Hosts: 7},
		{Time: at(2, 14, 0), Playbook: "playbooks/web.yml", Mode: "apply", Limit: "web", Result: "ok",
			Duration: "1m30s", Hosts: 3, Changed: 1},
	}
	for i, p := range m.pbs {
		if p.Path == "playbooks/upgrade.yml" {
			m.cursor = i
			m.tags[tagKey(p)] = &tagState{tags: []TagInfo{{"apt", 4}, {"reboot", 2}, {"hold", 1}}}
		}
	}
	return m
}

// The stub ansible-playbook: canned output per stage, with Ansible's own colours.
const shotStub = `#!/bin/sh
d=$(dirname "$0")
for a in "$@"; do
  case $a in
    --syntax-check) cat "$d/syntax.out"; exit 0 ;;
    --list-hosts) cat "$d/hosts.out"; exit 0 ;;
    --check) cat "$d/check.out"; exit 0 ;;
  esac
done
exit 1
`

func shotCheckOutput() string {
	g, y, c, r, z := "\x1b[0;32m", "\x1b[0;33m", "\x1b[0;36m", "\x1b[0;31m", "\x1b[0m"
	var sb strings.Builder
	w := func(s string) { sb.WriteString(s + "\n") }
	head := func(s string) { w(s + " " + strings.Repeat("*", max(3, 72-len(s)))) }
	hosts := []string{"web1.example.org", "web2.example.org", "web3.example.org"}
	w("")
	head("PLAY [Upgrade the packages]")
	w("")
	head("TASK [Gathering Facts]")
	for _, h := range hosts {
		w(g + "ok: [" + h + "]" + z)
	}
	w("")
	head("TASK [upgrade : Update the package cache]")
	for _, h := range hosts {
		w(y + "changed: [" + h + "]" + z)
	}
	w("")
	head("TASK [upgrade : Hold the packages listed in upgrade_hold]")
	for _, h := range hosts {
		w(c + "skipping: [" + h + "]" + z)
	}
	w("")
	head("TASK [upgrade : Upgrade the packages]")
	w(y + "The following packages will be upgraded:" + z)
	w(y + "  libssl3 nginx nginx-common openssl" + z)
	for _, h := range hosts {
		w(y + "changed: [" + h + "]" + z)
	}
	w("")
	head("TASK [upgrade : Write /etc/apt/apt.conf.d/50unattended-upgrades]")
	w(r + "--- before: /etc/apt/apt.conf.d/50unattended-upgrades" + z)
	w(g + "+++ after: /etc/apt/apt.conf.d/50unattended-upgrades" + z)
	w(c + "@@ -1,3 +1,3 @@" + z)
	w(` Unattended-Upgrade::Origins-Pattern { "origin=Debian"; };`)
	w(r + `-Unattended-Upgrade::Automatic-Reboot "true";` + z)
	w(g + `+Unattended-Upgrade::Automatic-Reboot "false";` + z)
	w("")
	for _, h := range hosts {
		w(y + "changed: [" + h + "]" + z)
	}
	w("")
	head("TASK [upgrade : Reboot when the kernel changed]")
	for _, h := range hosts {
		w(c + "skipping: [" + h + "]" + z)
	}
	w("")
	head("PLAY RECAP")
	for _, h := range hosts {
		w(fmt.Sprintf("%s%s%s : %sok=5%s %schanged=3%s unreachable=0 failed=0 %sskipped=2%s rescued=0 ignored=0",
			y, h, z, g, z, y, z, c, z))
	}
	return sb.String()
}

// shotRun runs check+apply against the stub up to the y / n question.
func shotRun(t *testing.T, m model) model {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stub is a shell script")
	}
	bin := t.TempDir()
	files := map[string]string{
		"ansible-playbook": shotStub,
		"syntax.out":       "\nplaybook: playbooks/upgrade.yml\n",
		"hosts.out": "\nplaybook: playbooks/upgrade.yml\n\n  play #1 (prod): Upgrade the packages\tTAGS: []\n" +
			"    pattern: ['prod']\n    hosts (3):\n      web1.example.org\n      web2.example.org\n      web3.example.org\n",
		"check.out": shotCheckOutput(),
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	target := Target{Playbook: "playbooks/upgrade.yml", Inventory: "inventory", Limit: "web"}
	rs, err := newRunState(t.TempDir(), t.TempDir(), target, ModeCheckApply, shotW, shotH)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rs.close)
	rs.bar = progress.New(progress.WithGradient("#7aa2f7", "#bb9af7"), progress.WithoutPercentage(),
		progress.WithColorProfile(termenv.TrueColor))
	cmd := rs.startNext()
	for steps := 0; cmd != nil && !rs.awaitConfirm; steps++ {
		if steps > 10000 {
			t.Fatal("run did not reach the question")
		}
		switch msg := cmd().(type) {
		case lineMsg:
			cmd = rs.onLine(string(msg))
		case stageDoneMsg:
			cmd = rs.finishStage(msg.err)
		default:
			t.Fatalf("unexpected message %T", msg)
		}
	}
	if !rs.awaitConfirm {
		t.Fatalf("no question; console:\n%s", ansi.Strip(strings.Join(rs.lines, "\n")))
	}
	// steady numbers instead of the few milliseconds of the stub
	for i, d := range []time.Duration{2 * time.Second, 3 * time.Second, 64 * time.Second} {
		s := &rs.stages[i]
		s.dur = d
		for k, l := range rs.lines { // the "✓ stage  0s" line of the console
			if strings.HasPrefix(ansi.Strip(l), "✓ "+s.name+"  ") {
				rs.lines[k] = okStyle.Render("✓ " + s.name + "  " + d.String())
			}
		}
	}
	rs.splitW = 44
	rs.started = time.Now().Add(-71 * time.Second)
	home, _ := os.UserHomeDir()
	rs.logPath = filepath.Join(home, "src", "infra", "logs", "ansible-menu", "20261207T084512Z-upgrade-check+apply.log")
	rs.resize(shotW, shotH)
	m.run, m.screen = rs, screenRun
	return m
}

func TestScreenshots(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
	v, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatal(err)
	}
	saveVersion := version
	version = strings.TrimSpace(string(v))
	t.Cleanup(func() { version = saveVersion })

	dir := t.TempDir()
	if os.Getenv("ANSIBLE_MENU_SCREENSHOTS") != "" {
		dir = "docs"
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m := shotModel(t)
	shots := []struct {
		name string
		m    model
	}{{"list", m}}

	// the run form with the second preset filled in
	f := send(m, "enter", "down", "down", "down", "down", "down", "right", "right", "enter")
	if f.form == nil || f.form.inputs[fLimit].Value() != "web1.example.org" {
		t.Fatalf("preset not filled: %+v", f.form)
	}
	shots = append(shots, struct {
		name string
		m    model
	}{"form", f})
	shots = append(shots, struct {
		name string
		m    model
	}{"run", shotRun(t, m)})

	for _, s := range shots {
		v := s.m.View()
		if strings.Contains(v, os.TempDir()) || strings.Contains(v, "/var/folders/") {
			t.Errorf("%s: a temp path on the screen", s.name)
		}
		out := toSVG(v, shotW)
		if err := xml.Unmarshal([]byte(out), new(struct{})); err != nil {
			t.Fatalf("%s: SVG does not parse: %v", s.name, err)
		}
		p := filepath.Join(dir, "screenshot-"+s.name+".svg")
		if err := os.WriteFile(p, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", p)
	}
}

// --- ANSI screen → SVG (port of the tosvg.py used for helm-menu: box lines as vector paths, block cells as rects)

const (
	svgFS, svgCW, svgLH, svgPad = 13.0, 7.8, 17.0, 14.0 // font size, cell width (0.6em), line height, padding
	svgFont                     = "ui-monospace,SFMono-Regular,Menlo,Consolas,'DejaVu Sans Mono',monospace"
	svgBG, svgFG                = "#1a1b26", "#c0caf5"
)

// Ansible's 16 colours in the palette of the TUI (Tokyo Night).
var svgANSI = [16]string{"#15161e", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#a9b1d6",
	"#414868", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#c0caf5"}

type svgSeg struct {
	text           string
	fg, bg         string
	bold, reversed bool
}

var sgrRe = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

func parseANSI(line string) []svgSeg {
	var segs []svgSeg
	var cur svgSeg
	emit := func(s string) {
		if s != "" {
			seg := cur
			seg.text = s
			segs = append(segs, seg)
		}
	}
	last := 0
	for _, loc := range sgrRe.FindAllStringSubmatchIndex(line, -1) {
		emit(ansi.Strip(line[last:loc[0]])) // other escapes (none expected) dropped
		last = loc[1]
		var codes []int
		for _, c := range strings.Split(line[loc[2]:loc[3]], ";") {
			n, _ := strconv.Atoi(c)
			codes = append(codes, n)
		}
		for j := 0; j < len(codes); j++ {
			switch c := codes[j]; {
			case c == 0:
				cur = svgSeg{}
			case c == 1:
				cur.bold = true
			case c == 22:
				cur.bold = false
			case c == 7:
				cur.reversed = true
			case c == 27:
				cur.reversed = false
			case c == 39:
				cur.fg = ""
			case c == 49:
				cur.bg = ""
			case c >= 30 && c <= 37:
				cur.fg = svgANSI[c-30]
			case c >= 90 && c <= 97:
				cur.fg = svgANSI[c-90+8]
			case c >= 40 && c <= 47:
				cur.bg = svgANSI[c-40]
			case (c == 38 || c == 48) && j+4 < len(codes) && codes[j+1] == 2:
				v := fmt.Sprintf("#%02x%02x%02x", codes[j+2], codes[j+3], codes[j+4])
				if c == 38 {
					cur.fg = v
				} else {
					cur.bg = v
				}
				j += 4
			case (c == 38 || c == 48) && j+2 < len(codes) && codes[j+1] == 5:
				j += 2 // 256 colours: not used with the TrueColor profile
			}
		}
	}
	emit(ansi.Strip(line[last:]))
	return segs
}

var svgBox = map[rune]string{'─': "h", '│': "v", '╭': "tl", '╮': "tr", '╰': "bl", '╯': "br"}

func toSVG(screen string, cols int) string {
	lines := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	w := int(float64(cols)*svgCW + 2*svgPad)
	h := int(float64(len(lines))*svgLH + 2*svgPad)
	var o bytes.Buffer
	fmt.Fprintf(&o, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" font-family="%s" font-size="%g">`+"\n",
		w, h, w, h, html.EscapeString(svgFont), svgFS)
	fmt.Fprintf(&o, `<rect width="%d" height="%d" rx="8" fill="%s"/>`+"\n", w, h, svgBG)
	for n, line := range lines {
		y := svgPad + float64(n)*svgLH
		col := 0
		for _, s := range parseANSI(line) {
			fg, bg := s.fg, s.bg
			if fg == "" {
				fg = svgFG
			}
			if s.reversed {
				if bg == "" {
					bg = svgBG
				}
				fg, bg = bg, fg
			}
			runes := []rune(s.text)
			x0 := svgPad + float64(col)*svgCW
			if bg != "" {
				fmt.Fprintf(&o, `<rect x="%.1f" y="%.1f" width="%.1f" height="%g" fill="%s"/>`+"\n",
					x0, y, float64(ansi.StringWidth(s.text))*svgCW, svgLH, bg)
			}
			var text strings.Builder
			k := 0
			for _, ch := range runes {
				cw := ansi.StringWidth(string(ch))
				cx0 := svgPad + float64(col+k)*svgCW
				if kind, ok := svgBox[ch]; ok {
					text.WriteRune(' ')
					fmt.Fprintf(&o, `<path d="%s" fill="none" stroke="%s" stroke-width="1"/>`+"\n", boxPath(kind, cx0, y), fg)
				} else if ch == '█' || ch == '░' {
					text.WriteRune(' ')
					op := ""
					if ch == '░' {
						op = ` fill-opacity="0.3"`
					}
					fmt.Fprintf(&o, `<rect x="%.2f" y="%.1f" width="%.2f" height="%g" fill="%s"%s/>`+"\n",
						cx0, y+3, svgCW, svgLH-6, fg, op)
				} else {
					text.WriteRune(ch)
				}
				k += cw
			}
			if strings.TrimSpace(text.String()) != "" {
				attr := fmt.Sprintf(` fill="%s"`, fg)
				if s.bold {
					attr += ` font-weight="bold"`
				}
				fmt.Fprintf(&o, `<text x="%.1f" y="%.1f"%s xml:space="preserve">%s</text>`+"\n",
					x0, y+svgLH-4.5, attr, html.EscapeString(text.String()))
			}
			col += k
		}
	}
	o.WriteString("</svg>\n")
	return o.String()
}

// boxPath: a box-drawing cell as a vector path, so the lines meet without the gaps of a font.
func boxPath(kind string, x0, y0 float64) string {
	cx, cy := x0+svgCW/2, y0+svgLH/2
	switch kind {
	case "h":
		return fmt.Sprintf("M%.2f %.2fH%.2f", x0, cy, x0+svgCW)
	case "v":
		return fmt.Sprintf("M%.2f %.2fV%.2f", cx, y0, y0+svgLH)
	}
	r := svgCW / 2
	sx, sy := -1.0, -1.0
	if kind == "tl" || kind == "bl" {
		sx = 1 // the horizontal arm goes right
	}
	if kind == "tl" || kind == "tr" {
		sy = 1 // the vertical arm goes down
	}
	hx, vy := x0, y0
	if sx > 0 {
		hx = x0 + svgCW
	}
	if sy > 0 {
		vy = y0 + svgLH
	}
	sweep := 1
	if kind == "tl" || kind == "br" {
		sweep = 0
	}
	return fmt.Sprintf("M%.2f %.2fH%.2fA%.2f %.2f 0 0 %d %.2f %.2fV%.2f", hx, cy, cx+sx*r, r, r, sweep, cx, cy+sy*r, vy)
}
