package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

const sampleInventory = `{
  "_meta": {"hostvars": {"web1": {"secret": "x"}}},
  "all": {"children": ["ungrouped", "web", "db", "site"]},
  "web": {"hosts": ["web1", "web2"]},
  "db": {"hosts": ["db1"]},
  "site": {"children": ["web", "db"], "hosts": ["lb1"]},
  "ungrouped": {"hosts": ["solo"]}
}`

func TestInventory(t *testing.T) {
	inv, err := parseInventory([]byte(sampleInventory))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(inv.Hosts, []string{"db1", "lb1", "solo", "web1", "web2"}) {
		t.Errorf("hosts %q", inv.Hosts)
	}
	if !reflect.DeepEqual(inv.Groups["site"], []string{"db1", "lb1", "web1", "web2"}) {
		t.Errorf("site %q", inv.Groups["site"])
	}
	if !reflect.DeepEqual(inv.GroupNames(), []string{"db", "site", "web"}) {
		t.Errorf("groups %q", inv.GroupNames())
	}
	for limit, want := range map[string][]string{
		"":                {"db1", "lb1", "solo", "web1", "web2"},
		"web":             {"web1", "web2"},
		"site:!web":       {"db1", "lb1"},
		"site,&web,!web2": {"web1"},
		"db1,solo":        {"db1", "solo"},
		"nothere":         nil,
	} {
		got, ok := inv.Match(limit)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %q %v", limit, got, ok)
		}
	}
	if _, ok := inv.Match("web*"); ok {
		t.Error("wildcard resolved")
	}
}

func TestNaturalLess(t *testing.T) {
	s := []string{"node10.example.org", "node3.example.org", "db2", "node9.example.org", "node03b", "a", "node100"}
	naturalSort(s)
	want := []string{"a", "db2", "node3.example.org", "node03b", "node9.example.org", "node10.example.org", "node100"}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("%q", s)
	}
}

func TestResolveInventory(t *testing.T) {
	t.Setenv(EnvInventory, "")
	t.Setenv("ANSIBLE_INVENTORY", "")
	root := t.TempDir()
	if inv, src := ResolveInventory(root, ""); inv != "" || src != "Ansible default" {
		t.Errorf("empty repo: %q %q", inv, src)
	}
	if err := os.Mkdir(filepath.Join(root, "inventory"), 0o755); err != nil {
		t.Fatal(err)
	}
	if inv, _ := ResolveInventory(root, ""); inv != "inventory" {
		t.Errorf("inventory/: %q", inv)
	}
	if err := os.WriteFile(filepath.Join(root, "ansible.cfg"), []byte("[defaults]\ninventory = hosts.ini\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if inv, src := ResolveInventory(root, ""); inv != "" || src != "ansible.cfg" {
		t.Errorf("ansible.cfg: %q %q", inv, src)
	}
	if inv, _ := ResolveInventory(root, "other"); inv != "other" {
		t.Errorf("flag: %q", inv)
	}
}
