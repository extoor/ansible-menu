package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// EnvRoot overrides the repo root (after --root).
const EnvRoot = "ANSIBLE_MENU_ROOT"

// configPath is ~/.config/ansible-menu/config (or $XDG_CONFIG_HOME/ansible-menu/config).
func configPath() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "ansible-menu", "config")
}

// readConfigRoot returns root=… from the config file.
func readConfigRoot() string {
	f, err := os.Open(configPath())
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if v, ok := strings.CutPrefix(line, "root="); ok {
			return expandHome(strings.TrimSpace(v))
		}
	}
	return ""
}

// writeConfigRoot stores root=… in the config file.
func writeConfigRoot(root string) (string, error) {
	p := configPath()
	if p == "" {
		return "", errors.New("no home directory")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", err
	}
	return p, os.WriteFile(p, []byte("# ansible-menu settings\nroot="+root+"\n"), 0o600)
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// shortHome writes a path under the home folder as ~/…, for display: shorter, and the user name stays off the screen.
func shortHome(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || home == "/" {
		return p
	}
	if p == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
		return "~/" + filepath.ToSlash(rest)
	}
	return p
}

// looksLikeAnsibleRepo: the folder has an ansible.cfg, a playbooks/ folder or a playbook at the top.
func looksLikeAnsibleRepo(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "ansible.cfg")); err == nil {
		return true
	}
	if st, err := os.Stat(filepath.Join(dir, PlaybookDir)); err == nil && st.IsDir() {
		return true
	}
	pbs, _ := Discover(dir)
	return len(pbs) > 0
}

// gitRoot walks up from dir to the first folder that contains .git.
func gitRoot(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}

// ResolveRoot finds the repo to work in. Order: --root, $ANSIBLE_MENU_ROOT, config file, git root of the current
// directory (if it looks like an Ansible repo), the current directory itself. Returns the path and its source.
func ResolveRoot(flagRoot string) (root, source string, err error) {
	check := func(p, src string) (string, string, error) {
		abs, err := filepath.Abs(expandHome(p))
		if err != nil {
			return "", "", err
		}
		if st, err := os.Stat(abs); err != nil || !st.IsDir() {
			return "", "", fmt.Errorf("%s: %s is not a directory", src, abs)
		}
		return abs, src, nil
	}
	if flagRoot != "" {
		return check(flagRoot, "--root")
	}
	if v := os.Getenv(EnvRoot); v != "" {
		return check(v, "$"+EnvRoot)
	}
	if v := readConfigRoot(); v != "" {
		return check(v, shortHome(configPath()))
	}
	if wd, err := os.Getwd(); err == nil {
		if g := gitRoot(wd); g != "" && looksLikeAnsibleRepo(g) {
			return g, "git root of the current directory", nil
		}
		if looksLikeAnsibleRepo(wd) {
			return wd, "current directory", nil
		}
	}
	return "", "", fmt.Errorf("no Ansible repo found (ansible.cfg, %s/ or a playbook): run inside the repo, or use --root <dir>, $%s, or ansible-menu --set-root <dir>", PlaybookDir, EnvRoot)
}
