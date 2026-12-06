package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// drive runs the stages of a run without the TUI, answering the y / n question with confirm.
func drive(t *testing.T, rs *runState, confirm bool) {
	t.Helper()
	cmd := rs.startNext()
	for steps := 0; steps < 100000; steps++ {
		if cmd == nil {
			if rs.awaitConfirm {
				cmd = rs.confirm(confirm)
				continue
			}
			return
		}
		var msg tea.Msg = cmd()
		switch m := msg.(type) {
		case lineMsg:
			cmd = rs.onLine(string(m))
		case stageDoneMsg:
			cmd = rs.finishStage(m.err)
		default:
			t.Fatalf("unexpected message %T", msg)
		}
	}
	t.Fatal("run did not end")
}

// TestAnsibleRun runs a real playbook against localhost (connection local): check, then apply.
func TestAnsibleRun(t *testing.T) {
	if _, err := exec.LookPath("ansible-playbook"); err != nil {
		t.Skip("ansible-playbook not installed")
	}
	root := t.TempDir()
	out := filepath.Join(root, "out.txt")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(root, "hosts.yml"), []byte("all:\n  hosts:\n    localhost:\n      ansible_connection: local\n      ansible_python_interpreter: auto_silent\n"), 0o644))
	must(os.WriteFile(filepath.Join(root, "site.yml"), []byte(`# Writes a file.
- name: Write
  hosts: all
  gather_facts: false
  tasks:
    - name: The file
      ansible.builtin.copy:
        dest: "{{ dest }}"
        content: "{{ text }}\n"
        mode: "0600"
`), 0o644))
	inv, _ := ResolveInventory(root, "")
	if inv != "hosts.yml" {
		t.Fatalf("inventory %q", inv)
	}
	tg := Target{Playbook: "site.yml", Inventory: inv, Limit: "localhost", Extra: "dest=" + out + " text=hello db_password=x"}
	logs := filepath.Join(root, "logs")

	rs, err := newRunState(root, logs, tg, ModeCheckApply, 120, 40)
	must(err)
	drive(t, rs, false) // n at the question: only the check ran
	rs.close()
	if rs.result() != "cancelled" {
		t.Fatalf("result %s\n%s", rs.result(), strings.Join(rs.lines, "\n"))
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("check mode wrote the file")
	}
	if h := rs.stages[2].hosts; len(h) != 1 || h[0].Host != "localhost" || h[0].Changed != 1 {
		t.Fatalf("check recap %+v", h)
	}

	rs, err = newRunState(root, logs, tg, ModeCheckApply, 120, 40)
	must(err)
	drive(t, rs, true)
	rs.close()
	if rs.result() != "ok" {
		t.Fatalf("result %s\n%s", rs.result(), strings.Join(rs.lines, "\n"))
	}
	if b, err := os.ReadFile(out); err != nil || string(b) != "hello\n" {
		t.Fatalf("file %q %v", b, err)
	}
	log, err := os.ReadFile(rs.logPath)
	must(err)
	if strings.Contains(string(log), "\x1b[") || strings.Contains(string(log), "db_password=x") {
		t.Error("log has colour codes or the secret extra var")
	}
	h := ReadHistory(logs)
	if len(h) != 2 || h[0].Result != "ok" || h[0].Changed != 1 || h[1].Result != "cancelled" || h[0].Extra != "dest="+out+" text=hello db_password=***" {
		t.Errorf("history %+v", h)
	}

	// a failing host: apply without check, the stage fails with exit 2
	tg.Extra = "dest=/nonexistent-dir/x text=a"
	rs, err = newRunState(root, logs, tg, ModeApply, 120, 40)
	must(err)
	drive(t, rs, true)
	rs.close()
	if rs.result() != "failed" || rs.stages[2].hosts[0].Failed != 1 {
		t.Errorf("failing run: %s %+v", rs.result(), rs.stages[2].hosts)
	}
}
