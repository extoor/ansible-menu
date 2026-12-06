package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

const samplePlaybook = `# Upgrade the packages, one host at a time.
#
#   ansible-playbook -i inventory playbooks/upgrade.yml --check            # what would change
#   ansible-playbook -i inventory playbooks/upgrade.yml -l web1.example.org
#   ansible-playbook -i inventory playbooks/upgrade.yml -l web -e "serial=3 note='a b'" --tags=apt
#
# Settings in host_vars.
- name: Upgrade
  hosts: web
  tasks: []
- ansible.builtin.import_playbook: other.yml
`

func TestParsePlaybook(t *testing.T) {
	pb, ok, err := parsePlaybook("playbooks/upgrade.yml", []byte(samplePlaybook))
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if pb.Name != "upgrade" {
		t.Errorf("name %q", pb.Name)
	}
	wantDesc := []string{"Upgrade the packages, one host at a time.", "", "Settings in host_vars."}
	if !reflect.DeepEqual(pb.Desc, wantDesc) {
		t.Errorf("desc %q", pb.Desc)
	}
	wantPlays := []Play{{Name: "Upgrade", Hosts: "web"}, {Hosts: "import other.yml"}}
	if !reflect.DeepEqual(pb.Plays, wantPlays) {
		t.Errorf("plays %+v", pb.Plays)
	}
	if len(pb.Presets) != 3 {
		t.Fatalf("presets %+v", pb.Presets)
	}
	p0, p1, p2 := pb.Presets[0], pb.Presets[1], pb.Presets[2]
	if !p0.Check || p0.Note != "what would change" || p0.Line != "-i inventory playbooks/upgrade.yml --check" {
		t.Errorf("preset 0 %+v", p0)
	}
	if p0.Args != "--check" || p2.Args != `-l web -e 'serial=3 note='\''a b'\''' --tags=apt` {
		t.Errorf("args %q / %q", p0.Args, p2.Args)
	}
	if p1.Limit != "web1.example.org" || p1.Check {
		t.Errorf("preset 1 %+v", p1)
	}
	if p2.Limit != "web" || !reflect.DeepEqual(p2.Extra, []string{"serial=3 note='a b'"}) || p2.Tags != "apt" {
		t.Errorf("preset 2 %+v", p2)
	}
}

func TestParsePlaybookNotAPlaybook(t *testing.T) {
	for name, src := range map[string]string{
		"requirements": "roles:\n  - name: x\n",
		"tasks":        "- name: t\n  ansible.builtin.debug: {msg: hi}\n",
		"empty":        "",
		"scalar":       "hello\n",
	} {
		if _, ok, err := parsePlaybook(name+".yml", []byte(src)); ok || err != nil {
			t.Errorf("%s: ok=%v err=%v", name, ok, err)
		}
	}
	if _, _, err := parsePlaybook("bad.yml", []byte("- hosts: all\n  tasks: [\n")); err == nil {
		t.Error("broken playbook: no error")
	}
}

func TestShellWords(t *testing.T) {
	w, cmd, note := shellWords(`a "b c" 'd e' f\ g h#i # note # more`)
	if !reflect.DeepEqual(w, []string{"a", "b c", "d e", "f g", "h#i"}) {
		t.Errorf("words %q", w)
	}
	if cmd != `a "b c" 'd e' f\ g h#i ` || note != " note # more" {
		t.Errorf("cmd %q note %q", cmd, note)
	}
}

func TestDiscover(t *testing.T) {
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "playbooks"), 0o755))
	must(os.WriteFile(filepath.Join(root, "site.yml"), []byte("- hosts: all\n  tasks: []\n"), 0o644))
	must(os.WriteFile(filepath.Join(root, "requirements.yml"), []byte("roles: []\n"), 0o644))
	must(os.WriteFile(filepath.Join(root, "playbooks", "b.yaml"), []byte("- hosts: [a, b]\n"), 0o644))
	must(os.WriteFile(filepath.Join(root, "playbooks", "broken.yml"), []byte("- hosts: all\n  x: [\n"), 0o644))
	pbs, errs := Discover(root)
	var paths []string
	for _, p := range pbs {
		paths = append(paths, p.Path)
	}
	if !reflect.DeepEqual(paths, []string{"playbooks/b.yaml", "site.yml"}) {
		t.Errorf("paths %q", paths)
	}
	if pbs[0].Plays[0].Hosts != "a,b" {
		t.Errorf("hosts list %q", pbs[0].Plays[0].Hosts)
	}
	if len(errs) != 1 {
		t.Errorf("errs %v", errs)
	}
	if !looksLikeAnsibleRepo(root) {
		t.Error("not seen as an Ansible repo")
	}
}
