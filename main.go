// ansible-menu: TUI to check and run the Ansible playbooks of a repository.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
)

// Set at build time (-ldflags -X): version from ./VERSION, commit, build date.
var (
	version = "dev"
	commit  = "unknown"
	date    = "unknown"
)

func versionString() string {
	return fmt.Sprintf("ansible-menu %s (commit %s, built %s)", version, commit, date)
}

func main() {
	root := flag.String("root", "", "repo to work in (default: $"+EnvRoot+", config file, git root of the current directory, the current directory)")
	setRoot := flag.String("set-root", "", "save this repo as the default (config file) and exit")
	inventory := flag.String("inventory", "", "inventory passed as -i (default: $"+EnvInventory+"; none if ansible.cfg or $ANSIBLE_INVENTORY sets one; else inventory/, hosts, hosts.yml, … in the repo)")
	logDir := flag.String("logs", "", "folder for the run logs and the history (default: <root>/logs/ansible-menu); keep it out of git")
	list := flag.Bool("list", false, "print the playbooks and their last run, and exit (no TUI)")
	color := flag.String("color", "auto", "--list: colours: auto (only on a terminal, off with $NO_COLOR), always or never")
	showVersion := flag.Bool("version", false, "print version (and the resolved repo) and exit")
	logLevel := flag.String("log-level", envOr(EnvLogLevel, "info"), "log levels: debug, info, warn or error, and per component (main, discover, inventory, ansible), e.g. info,ansible=debug; default $"+EnvLogLevel+" or info")
	logFormat := flag.String("log-format", envOr(EnvLogFormat, "text"), "log format: text (key=value) or json; default $"+EnvLogFormat+" or text")
	flag.Parse()

	spec, err := ParseLogSpec(*logLevel)
	if err != nil {
		fail(err)
	}
	if err := SetupLogging(os.Stderr, spec, *logFormat); err != nil {
		fail(err)
	}

	if *setRoot != "" {
		abs, err := filepath.Abs(expandHome(*setRoot))
		if err != nil {
			fail(err)
		}
		if !looksLikeAnsibleRepo(abs) {
			fmt.Fprintf(os.Stderr, "warning: %s has no ansible.cfg, %s/ or playbook\n", abs, PlaybookDir)
		}
		p, err := writeConfigRoot(abs)
		if err != nil {
			fail(err)
		}
		fmt.Printf("default repo: %s (saved in %s)\n", shortHome(abs), shortHome(p))
		return
	}

	abs, source, err := ResolveRoot(*root)
	lg("main").Debug("repo resolved", "root", abs, "source", source, "err", err)
	if *showVersion {
		fmt.Println(versionString())
		if err != nil {
			fmt.Println("repo:", err)
		} else {
			fmt.Printf("repo: %s (from %s)\n", shortHome(abs), source)
		}
		return
	}
	if err != nil {
		fail(err)
	}
	inv, invSrc := ResolveInventory(abs, *inventory)
	ld := *logDir
	if ld == "" {
		ld = filepath.Join(abs, "logs", "ansible-menu")
	} else if ld, err = filepath.Abs(expandHome(ld)); err != nil {
		fail(err)
	}

	if *list {
		styles, err := newListStyles(os.Stdout, *color)
		if err != nil {
			fail(err)
		}
		fmt.Printf("repo: %s (from %s), inventory: %s (%s)\n", shortHome(abs), source, dash(inv), invSrc)
		printList(abs, ld, styles)
		return
	}

	// the TUI owns the terminal: its log goes to a file next to the run logs
	f, err := openLogFile(ld)
	if err != nil {
		fail(err)
	}
	defer f.Close()
	if err := SetupLogging(f, spec, *logFormat); err != nil {
		fail(err)
	}
	lg("main").Info("TUI started", "version", version, "root", abs, "inventory", inv, "inventory_source", invSrc,
		"log_level", spec.String())
	lp := layoutPath()
	saved := loadLayout(lp)
	m := newModel(abs, source, ld, inv, invSrc).withLayout(saved)
	final, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run()
	if fm, ok := final.(model); ok {
		if fm.run != nil && !fm.run.finished { // quit during a run: do not leave Ansible running alone
			fm.run.interrupt()
		}
		if fm.layout() != saved {
			if err := saveLayout(lp, fm.layout()); err != nil {
				lg("main").Warn("panel sizes not saved", "path", lp, "err", err)
			}
		}
	}
	if err != nil {
		fail(err)
	}
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// openLogFile opens <dir>/ansible-menu.log for appending, readable by the owner only.
func openLogFile(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(filepath.Join(dir, "ansible-menu.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "ansible-menu:", err)
	os.Exit(1)
}
