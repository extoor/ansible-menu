package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func testModel(t *testing.T) model {
	t.Helper()
	pb, _, err := parsePlaybook("playbooks/upgrade.yml", []byte(samplePlaybook))
	if err != nil {
		t.Fatal(err)
	}
	inv, err := parseInventory([]byte(sampleInventory))
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(t.TempDir(), "test", t.TempDir(), "inventory", "found in the repo")
	m.pbs = []Playbook{pb, {Path: "site.yml", Plays: []Play{{Name: "All", Hosts: "all"}}}}
	m.inv, m.invReady, m.loading = inv, true, false
	m.width, m.height = 120, 36
	m.history = []HistoryEntry{{Time: time.Now().Add(-time.Hour), Playbook: pb.Path, Mode: "check+apply", Limit: "web",
		Extra: "db_password=***", Result: "ok", Duration: "1m2s", Hosts: 2, Changed: 1}}
	return m
}

func send(m model, keys ...string) model {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "up":
			msg = tea.KeyMsg{Type: tea.KeyUp}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		nm, _ := m.Update(msg)
		m = nm.(model)
	}
	return m
}

// checkView: the screen is exactly width x height cells; ANSIBLE_MENU_SHOW=1 prints it.
func checkView(t *testing.T, name string, m model) {
	t.Helper()
	v := m.View()
	lines := strings.Split(v, "\n")
	if len(lines) != m.height {
		t.Errorf("%s: %d lines, want %d", name, len(lines), m.height)
	}
	for i, l := range lines[1 : len(lines)-1] { // header and footer may be shorter
		if w := ansi.StringWidth(l); w != m.width {
			t.Errorf("%s: line %d is %d wide: %q", name, i+1, w, ansi.Strip(l))
		}
	}
	if os.Getenv("ANSIBLE_MENU_SHOW") != "" {
		fmt.Printf("==== %s\n%s\n", name, ansi.Strip(v))
	}
}

func TestViews(t *testing.T) {
	m := testModel(t)
	checkView(t, "list", m)

	m = send(m, "enter")
	if m.screen != screenForm {
		t.Fatal("enter did not open the form")
	}
	if got := m.form.inputs[fLimit].Value(); got != "web" {
		t.Errorf("form does not start from the last run: limit %q", got)
	}
	if got := m.form.inputs[fExtra].Value(); got != "" {
		t.Errorf("a redacted extra var was copied into the form: %q", got)
	}
	checkView(t, "form", m)

	// limit: clear it, type "s", tab completes the names starting with s
	m = send(m, "down")
	for range 3 {
		nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
		m = nm.(model)
	}
	m = send(m, "s", "tab")
	if got := m.form.inputs[fLimit].Value(); got != "site" {
		t.Errorf("tab completion: %q", got)
	}
	m = send(m, "tab")
	if got := m.form.inputs[fLimit].Value(); got != "solo" {
		t.Errorf("second tab: %q", got)
	}
	// the preset field: 3rd preset fills the fields
	m = send(m, "down", "down", "down", "down", "right", "right", "enter")
	f := m.form
	if f.inputs[fLimit].Value() != "web" || f.inputs[fExtra].Value() != "serial=3 note='a b'" || f.inputs[fTags].Value() != "apt" || f.mode() != ModeCheckApply {
		t.Errorf("preset: limit %q extra %q tags %q mode %s", f.inputs[fLimit].Value(), f.inputs[fExtra].Value(), f.inputs[fTags].Value(), f.mode())
	}
	m = send(m, "right") // mode field is focused after a preset
	if m.form.mode() != ModeApply {
		t.Errorf("mode after right: %s", m.form.mode())
	}
	checkView(t, "form with preset", m)
	m = send(m, "esc")
	if m.screen != screenList {
		t.Error("esc did not go back")
	}
	m = send(m, "j")
	checkView(t, "list, second playbook", m)
}

// TestRunView renders the run screen of a real syntax check, when ANSIBLE_MENU_TEST_ROOT names an Ansible repo
// (local only: --syntax-check and --list-hosts do not connect to hosts).
func TestRunView(t *testing.T) {
	root := os.Getenv("ANSIBLE_MENU_TEST_ROOT")
	pbPath := os.Getenv("ANSIBLE_MENU_TEST_PLAYBOOK")
	if root == "" || pbPath == "" {
		t.Skip("ANSIBLE_MENU_TEST_ROOT / ANSIBLE_MENU_TEST_PLAYBOOK not set")
	}
	inv, _ := ResolveInventory(root, "")
	rs, err := newRunState(root, t.TempDir(), Target{Playbook: pbPath, Inventory: inv, Limit: os.Getenv("ANSIBLE_MENU_TEST_LIMIT")}, ModeSyntax, 130, 30)
	if err != nil {
		t.Fatal(err)
	}
	rs.stages = append(rs.stages, stage{name: "hosts", bin: "ansible-playbook", args: rs.target.PlaybookArgs("--list-hosts")})
	drive(t, rs, false)
	rs.close()
	m := testModel(t)
	m.width, m.height, m.run, m.screen = 130, 30, rs, screenRun
	checkView(t, "run", m)
	if rs.result() != "ok" {
		t.Errorf("result %s", rs.result())
	}
}
