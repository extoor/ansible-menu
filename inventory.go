package main

// The inventory: which one to pass (-i), and its groups and hosts for the limit field (ansible-inventory --list).
// Only the names are kept; host variables in the output (they can hold secrets) are dropped right after parsing.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// EnvInventory sets the inventory (after --inventory).
const EnvInventory = "ANSIBLE_MENU_INVENTORY"

// ResolveInventory returns the -i value (relative to root when inside it) and where it came from. Empty: none is
// passed, Ansible uses ansible.cfg or its default.
func ResolveInventory(root, flagInv string) (inv, source string) {
	if flagInv != "" {
		return flagInv, "--inventory"
	}
	if v := os.Getenv(EnvInventory); v != "" {
		return v, "$" + EnvInventory
	}
	if v := os.Getenv("ANSIBLE_INVENTORY"); v != "" {
		return "", "$ANSIBLE_INVENTORY"
	}
	if cfgInventory(filepath.Join(root, "ansible.cfg")) {
		return "", "ansible.cfg"
	}
	for _, c := range []string{"inventory", "inventories", "hosts", "hosts.yml", "hosts.yaml", "inventory.yml", "inventory.yaml", "hosts.ini", "inventory.ini"} {
		if _, err := os.Stat(filepath.Join(root, c)); err == nil {
			return c, "found in the repo"
		}
	}
	return "", "Ansible default"
}

// cfgInventory reports whether an ansible.cfg sets inventory in [defaults].
func cfgInventory(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	section := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		t := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			section = strings.ToLower(strings.Trim(t, "[]"))
			continue
		}
		k, _, ok := strings.Cut(t, "=")
		if ok && section == "defaults" && (strings.TrimSpace(k) == "inventory" || strings.TrimSpace(k) == "hostfile") {
			return true
		}
	}
	return false
}

// Inventory holds the groups (with all their hosts, children included) and the hosts.
type Inventory struct {
	Groups map[string][]string
	Hosts  []string
}

// GroupNames returns the groups sorted, all and ungrouped last.
func (inv Inventory) GroupNames() []string {
	var g []string
	for n := range inv.Groups {
		if n != "all" && n != "ungrouped" {
			g = append(g, n)
		}
	}
	sort.Strings(g)
	return g
}

// LoadInventory runs ansible-inventory --list in root.
func LoadInventory(ctx context.Context, root, inv string) (Inventory, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	args := []string{"--list"}
	if inv != "" {
		args = append([]string{"-i", inv}, args...)
	}
	out, err := cmdOutput(ctx, "inventory", root, ansibleEnv(false), "ansible-inventory", args...)
	if err != nil {
		return Inventory{}, err
	}
	return parseInventory(out)
}

func parseInventory(out []byte) (Inventory, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(out, &raw); err != nil {
		return Inventory{}, fmt.Errorf("ansible-inventory output: %w", err)
	}
	type group struct {
		Hosts    []string `json:"hosts"`
		Children []string `json:"children"`
	}
	groups := map[string]group{}
	for name, msg := range raw {
		if name == "_meta" {
			continue
		}
		var g group
		if err := json.Unmarshal(msg, &g); err != nil {
			return Inventory{}, fmt.Errorf("ansible-inventory group %s: %w", name, err)
		}
		groups[name] = g
	}
	inv := Inventory{Groups: map[string][]string{}}
	var expand func(name string, seen map[string]bool) []string
	expand = func(name string, seen map[string]bool) []string {
		if seen[name] {
			return nil
		}
		seen[name] = true
		g := groups[name]
		hosts := append([]string(nil), g.Hosts...)
		for _, c := range g.Children {
			hosts = append(hosts, expand(c, seen)...)
		}
		return hosts
	}
	all := map[string]bool{}
	for name := range groups {
		hs := uniqSorted(expand(name, map[string]bool{}))
		inv.Groups[name] = hs
		for _, h := range hs {
			all[h] = true
		}
	}
	for h := range all {
		inv.Hosts = append(inv.Hosts, h)
	}
	naturalSort(inv.Hosts)
	return inv, nil
}

func uniqSorted(s []string) []string {
	naturalSort(s)
	out := s[:0]
	for i, v := range s {
		if i == 0 || v != s[i-1] {
			out = append(out, v)
		}
	}
	return out
}

// Match counts the hosts a simple limit selects: names and groups joined by , or :, with !x (except) and &x (and).
// Patterns with wildcards or regexes are not resolved: ok is false then (ansible --list-hosts tells).
func (inv Inventory) Match(limit string) (hosts []string, ok bool) {
	limit = strings.TrimSpace(limit)
	if limit == "" {
		return inv.Hosts, true
	}
	set := map[string]bool{}
	var and, not [][]string
	for _, part := range strings.FieldsFunc(limit, func(r rune) bool { return r == ',' || r == ':' }) {
		op := ""
		if strings.HasPrefix(part, "!") || strings.HasPrefix(part, "&") {
			op, part = part[:1], part[1:]
		}
		if strings.ContainsAny(part, "*?[]~") {
			return nil, false
		}
		var hs []string
		if g, found := inv.Groups[part]; found {
			hs = g
		} else {
			hs = []string{part}
			if !contains(inv.Hosts, part) {
				hs = nil
			}
		}
		switch op {
		case "!":
			not = append(not, hs)
		case "&":
			and = append(and, hs)
		default:
			for _, h := range hs {
				set[h] = true
			}
		}
	}
	for _, a := range and {
		keep := map[string]bool{}
		for _, h := range a {
			if set[h] {
				keep[h] = true
			}
		}
		set = keep
	}
	for _, n := range not {
		for _, h := range n {
			delete(set, h)
		}
	}
	for h := range set {
		hosts = append(hosts, h)
	}
	naturalSort(hosts)
	return hosts, true
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// naturalLess compares names with the numbers in them as numbers: node3 < node10.
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := digitsPrefix(a), digitsPrefix(b)
		if da != "" && db != "" {
			na, nb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[len(da):], b[len(db):]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digitsPrefix(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}

func naturalSort(s []string) { sort.Slice(s, func(i, j int) bool { return naturalLess(s[i], s[j]) }) }
