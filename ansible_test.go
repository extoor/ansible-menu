package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRedactExtraVars(t *testing.T) {
	for in, want := range map[string]string{
		"serial=3 db_password=hunter2 api_token='a b' x=1": "serial=3 db_password=*** api_token=*** x=1",
		`{"user": "x", "ssh_key": "y"}`:                    "{***}",
		`{"user": "x"}`:                                    `{"user": "x"}`,
		"@vars/secret.yml":                                 "@vars/secret.yml",
		"":                                                 "",
	} {
		if got := RedactExtraVars(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	got := RedactArgs([]string{"-i", "inv", "pb.yml", "-e", "token=abc", "--extra-vars=password=x", "-l", "web"})
	want := []string{"-i", "inv", "pb.yml", "-e", "token=***", "--extra-vars=password=***", "-l", "web"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("RedactArgs %q", got)
	}
}

func TestPlaybookArgs(t *testing.T) {
	tg := Target{Playbook: "playbooks/x.yml", Inventory: "inventory", Limit: " web ", Extra: "a=1", Tags: "t1", SkipTags: "t2"}
	got := tg.PlaybookArgs("--check", "--diff")
	want := []string{"-i", "inventory", "playbooks/x.yml", "-l", "web", "-e", "a=1", "-t", "t1", "--skip-tags", "t2", "--check", "--diff"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("args %q", got)
	}
	if got := (Target{Playbook: "x.yml"}).PlaybookArgs(); !reflect.DeepEqual(got, []string{"x.yml"}) {
		t.Errorf("bare args %q", got)
	}
	if s := shellJoin([]string{"-e", "a=1 b='2'", "-l", "web:!db"}); s != `-e 'a=1 b='\''2'\''' -l 'web:!db'` {
		t.Errorf("shellJoin %s", s)
	}
}

func TestRecapReader(t *testing.T) {
	var r RecapReader
	for _, l := range []string{
		"web1 : ok=3 changed=1 unreachable=0 failed=0", // before the recap: ignored
		"PLAY RECAP *********",
		"\x1b[0;33mweb1.example.org\x1b[0m          : \x1b[0;32mok=12  \x1b[0m \x1b[0;33mchanged=2   \x1b[0m unreachable=0    failed=0    skipped=4    rescued=0    ignored=0",
		"web2                       : ok=1    changed=0    unreachable=1    failed=0    skipped=0    rescued=0    ignored=0",
		"db1 : ok=5 changed=0 unreachable=0 failed=2 skipped=1 rescued=0 ignored=1",
		"",
	} {
		r.Add(l)
	}
	want := []Recap{
		{Host: "web1.example.org", OK: 12, Changed: 2, Skipped: 4},
		{Host: "web2", OK: 1, Unreachable: 1},
		{Host: "db1", OK: 5, Failed: 2, Skipped: 1, Ignored: 1},
	}
	if !reflect.DeepEqual(r.Hosts, want) {
		t.Fatalf("recap %+v", r.Hosts)
	}
	if h, c, f, u := Totals(r.Hosts); h != 3 || c != 1 || f != 1 || u != 1 {
		t.Errorf("totals %d %d %d %d", h, c, f, u)
	}
}

func collect(t *testing.T, name string, args ...string) ([]string, error, *Proc) {
	t.Helper()
	lines := make(chan string, 16)
	done := make(chan error, 1)
	p, err := Stream(t.TempDir(), []string{"X_TEST=1"}, lines, done, name, args...)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for l := range lines {
		out = append(out, l)
	}
	return out, <-done, p
}

func TestStream(t *testing.T) {
	out, err, _ := collect(t, "sh", "-c", `echo one; echo two >&2; echo "$X_TEST"; read x || echo no-stdin; exit 2`)
	if !reflect.DeepEqual(out, []string{"one", "two", "1", "no-stdin"}) {
		t.Errorf("lines %q", out)
	}
	if exitCode(err) != 2 || explainExit(2) != "a host failed" {
		t.Errorf("exit %v", err)
	}
}

func TestStreamInterrupt(t *testing.T) {
	lines := make(chan string, 16)
	done := make(chan error, 1)
	// short sleeps: a SIGINT ignored by the caller (CI runners) stays ignored in sleep, the trap still runs
	p, err := Stream(t.TempDir(), nil, lines, done, "sh", "-c", `trap 'echo got-int; exit 99' INT; echo ready; while :; do sleep 0.2; done`)
	if err != nil {
		t.Fatal(err)
	}
	if l := <-lines; l != "ready" {
		t.Fatalf("first line %q", l)
	}
	p.Interrupt()
	var out []string
	for l := range lines {
		out = append(out, l)
	}
	select {
	case err := <-done:
		if exitCode(err) != 99 || !reflect.DeepEqual(out, []string{"got-int"}) {
			t.Errorf("exit %v, lines %q", err, out)
		}
	case <-time.After(10 * time.Second):
		p.Kill()
		t.Fatal("no exit after SIGINT")
	}
}

func TestHistory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	t0 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("x", 7200))
	for i, pb := range []string{"a.yml", "b.yml", "a.yml"} {
		if err := AppendHistory(dir, HistoryEntry{Time: t0.Add(time.Duration(i) * time.Minute), Playbook: pb, Mode: "check", Result: "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	st, err := os.Stat(filepath.Join(dir, historyFile))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("history file %v %v", st, err)
	}
	h := ReadHistory(dir)
	if len(h) != 3 || h[0].Playbook != "a.yml" || !h[0].Time.Equal(t0.Add(2*time.Minute)) {
		t.Fatalf("history %+v", h)
	}
	if a := historyFor(h, "a.yml", 5); len(a) != 2 {
		t.Errorf("for a.yml %+v", a)
	}
	b, _ := os.ReadFile(filepath.Join(dir, historyFile))
	if !strings.Contains(string(b), `"time":"2026-01-02T03:04:05+02:00"`) {
		t.Errorf("time not stored with its offset: %s", b)
	}
}

func TestRunStages(t *testing.T) {
	root := t.TempDir()
	tg := Target{Playbook: "playbooks/x.yml", Inventory: "inventory"}
	names := func(m Mode) []string {
		rs, err := newRunState(root, filepath.Join(root, "logs"), tg, m, 100, 30)
		if err != nil {
			t.Fatal(err)
		}
		defer rs.close()
		var n []string
		for _, s := range rs.stages {
			if s.gate {
				n = append(n, "y?")
			}
			n = append(n, s.name)
		}
		return n
	}
	for m, want := range map[Mode][]string{
		ModeCheck:      {"syntax check", "hosts", "check --diff"},
		ModeCheckApply: {"syntax check", "hosts", "check --diff", "y?", "apply --diff"},
		ModeApply:      {"syntax check", "hosts", "y?", "apply --diff"},
		ModeSyntax:     {"syntax check"},
		ModeLint:       {"ansible-lint"},
	} {
		if got := names(m); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %q", m, got)
		}
	}
}

func TestParseListTasks(t *testing.T) {
	out := `playbook: playbooks/site.yml

  play #1 (all): Main	TAGS: [docker,net,base]
    tasks:
      Set the id	TAGS: [base, docker, net]
      base : Users	TAGS: [base, user]

  play #2 (web): Web	TAGS: []
    tasks:
      web : Config	TAGS: [web]
      web : Untagged	TAGS: []

  play #3 (all): Docker	TAGS: [docker, later]
      TASK TAGS: [docker, later]
`
	got := parseListTasks(out)
	want := []TagInfo{{"base", 2}, {"docker", 1}, {"later", 0}, {"net", 1}, {"user", 1}, {"web", 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}
