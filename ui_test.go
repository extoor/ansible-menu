package main

import (
	"context"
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
		case " ":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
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

	// enter on the mode does nothing; ↑ on the first field stays there (no wrap to Start)
	m = send(m, "enter", "up")
	if m.form.field != fMode || m.screen != screenForm || m.form.confirm {
		t.Fatalf("enter / up on mode: field %d screen %d", m.form.field, m.screen)
	}
	// ↓ to the hosts, enter opens the host list with the current limit ticked
	m = send(m, "down", "enter")
	p := m.form.picker
	if p == nil || !p.sel["web"] {
		t.Fatalf("picker not open or web not ticked: %+v", p)
	}
	checkView(t, "host picker", m)
	m = send(m, "d", "b") // filter: db, db1
	if v := p.visible(); len(v) != 2 || p.items[v[0]].name != "db" {
		t.Fatalf("filter: %v", v)
	}
	m = send(m, " ") // tick the db group
	checkView(t, "host picker, filtered", m)
	m = send(m, "enter")
	if got := m.form.inputs[fLimit].Value(); got != "db,web" || m.form.picker != nil || m.form.field != fLimit {
		t.Fatalf("after the picker: limit %q, field %d", got, m.form.field)
	}
	// Start is reached only by moving down to it; enter there opens the confirmation; n goes back, nothing runs
	m = send(m, "down", "down", "down", "down", "down")
	if m.form.field != fStart {
		t.Fatalf("field %d, want Start", m.form.field)
	}
	m = send(m, "enter")
	if !m.form.confirm {
		t.Fatal("Start did not ask")
	}
	checkView(t, "confirm", m)
	m = send(m, "n")
	if m.form.confirm || m.screen != screenForm || m.run != nil {
		t.Fatal("n did not go back to the form")
	}
	// enter in a text field moves to Start, never starts
	m = send(m, "up", "up", "up", "up")
	if m.form.field != fExtra {
		t.Fatalf("field %d, want extra vars", m.form.field)
	}
	m = send(m, "x", "=", "1", "enter")
	if m.form.field != fExtra || m.form.confirm || m.run != nil {
		t.Fatal("enter in extra vars did something")
	}
	// the preset line: 3rd preset fills the fields, the focus stays
	m = send(m, "down", "down", "down")
	if m.form.field != fPresets || m.form.presetSel != -1 {
		t.Fatalf("preset field %d sel %d", m.form.field, m.form.presetSel)
	}
	m = send(m, "enter") // nothing chosen: changes nothing
	if m.form.inputs[fTags].Value() != "" || m.form.presetUsed != -1 {
		t.Fatal("enter on 'none' filled something")
	}
	m = send(m, "left", "enter") // left from none: the last (3rd) preset
	f := m.form
	if f.inputs[fLimit].Value() != "web" || f.inputs[fExtra].Value() != "serial=3 note='a b'" || f.inputs[fTags].Value() != "apt" || f.mode() != ModeCheckApply || f.field != fPresets || f.confirm {
		t.Errorf("preset: limit %q extra %q tags %q mode %s field %d", f.inputs[fLimit].Value(), f.inputs[fExtra].Value(), f.inputs[fTags].Value(), f.mode(), f.field)
	}
	m = send(m, "up", "up", "up", "up", "up", "right")
	if m.form.field != fMode || m.form.mode() != ModeApply {
		t.Errorf("mode after right: %s (field %d)", m.form.mode(), m.form.field)
	}
	checkView(t, "form with preset", m)
	m = send(m, "down", "down", "down", "down", "down", "down", "enter")
	checkView(t, "confirm apply", m)
	m = send(m, "esc", "esc")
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

// TestRealPicker renders the host list of a real repo (ANSIBLE_MENU_TEST_ROOT, ANSIBLE_MENU_TEST_PLAYBOOK); reading
// the inventory is local.
func TestRealPicker(t *testing.T) {
	root, pbPath := os.Getenv("ANSIBLE_MENU_TEST_ROOT"), os.Getenv("ANSIBLE_MENU_TEST_PLAYBOOK")
	if root == "" || pbPath == "" {
		t.Skip("ANSIBLE_MENU_TEST_ROOT / ANSIBLE_MENU_TEST_PLAYBOOK not set")
	}
	invArg, src := ResolveInventory(root, "")
	inv, err := LoadInventory(context.Background(), root, invArg)
	if err != nil {
		t.Fatal(err)
	}
	pbs, _ := Discover(root)
	m := newModel(root, "test", t.TempDir(), invArg, src)
	m.pbs, m.inv, m.invReady, m.loading, m.width, m.height = pbs, inv, true, false, 130, 40
	for i, p := range pbs {
		if p.Path == pbPath {
			m.cursor = i
		}
	}
	m = send(m, "enter", "enter", "enter")
	checkView(t, "real picker", m)
}

func TestTagPicker(t *testing.T) {
	m := testModel(t)
	m = send(m, "enter")
	m.tags[tagKey(m.form.pb)] = &tagState{tags: []TagInfo{{"apt", 3}, {"docker", 2}, {"never", 1}}}
	m = send(m, "down", "down", "down") // mode → hosts → extra vars → tags
	if m.form.field != fTags {
		t.Fatalf("field %d", m.form.field)
	}
	m = send(m, "enter")
	p := m.form.picker
	if p == nil || p.target != fTags || len(p.items) != 5 {
		t.Fatalf("tag picker %+v", p)
	}
	m = send(m, " ", "down", " ") // apt, docker
	checkView(t, "tag picker", m)
	m = send(m, "enter")
	if got := m.form.inputs[fTags].Value(); got != "apt,docker" || m.form.field != fTags || m.form.confirm {
		t.Fatalf("tags %q field %d", got, m.form.field)
	}
	// enter again on the field opens the list again, never the confirmation
	m = send(m, "enter")
	if m.form.picker == nil || m.form.confirm {
		t.Fatal("second enter on tags did not reopen the list")
	}
	m = send(m, "esc")
	// skip tags: the current value is ticked again when the list opens
	m = send(m, "down")
	if m.form.field != fSkip {
		t.Fatalf("field %d", m.form.field)
	}
	m = send(m, "u", "n", "t", "a", "g", "g", "e", "d", "enter")
	if p := m.form.picker; p == nil || p.target != fSkip || !p.sel["untagged"] {
		t.Fatalf("skip picker %+v", p)
	}
	m = send(m, "esc")
	checkView(t, "form with tags", m)
	if m.form.inputs[fSkip].Value() != "untagged" {
		t.Errorf("esc changed the value: %q", m.form.inputs[fSkip].Value())
	}
	// no tags known yet: a notice, no list
	m.tags[tagKey(m.form.pb)] = &tagState{loading: true}
	m = send(m, "enter")
	if m.form.picker != nil || m.form.notice == "" {
		t.Error("tag list opened while the tags are being read")
	}
}

// TestRealTags reads the tags of a real playbook (ANSIBLE_MENU_TEST_ROOT, ANSIBLE_MENU_TEST_PLAYBOOK); local only.
func TestRealTags(t *testing.T) {
	root, pbPath := os.Getenv("ANSIBLE_MENU_TEST_ROOT"), os.Getenv("ANSIBLE_MENU_TEST_PLAYBOOK")
	if root == "" || pbPath == "" {
		t.Skip("ANSIBLE_MENU_TEST_ROOT / ANSIBLE_MENU_TEST_PLAYBOOK not set")
	}
	invArg, src := ResolveInventory(root, "")
	tags, err := ListTags(context.Background(), root, invArg, pbPath)
	if err != nil {
		t.Fatal(err)
	}
	pbs, _ := Discover(root)
	m := newModel(root, "test", t.TempDir(), invArg, src)
	m.pbs, m.invReady, m.loading, m.width, m.height = pbs, true, false, 130, 36
	for i, p := range pbs {
		if p.Path == pbPath {
			m.cursor = i
		}
	}
	m = send(m, "enter")
	m.tags[tagKey(m.form.pb)] = &tagState{tags: tags}
	checkView(t, "real form", m)
	m = send(m, "down", "down", "down", "enter")
	checkView(t, "real tags", m)
}
