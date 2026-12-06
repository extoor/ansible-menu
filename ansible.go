package main

// Running ansible-playbook / ansible-lint: the command lines of each mode, streaming the output, stopping a run
// (SIGINT to the whole process group first, so Ansible ends the current task and prints its recap), and reading
// the PLAY RECAP.

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// Target is what a run works on: the playbook and the form fields.
type Target struct {
	Playbook  string // path relative to the repo
	Inventory string // -i value; empty: none
	Limit     string
	Extra     string // one --extra-vars value: key=value pairs, JSON / YAML, or @file
	Tags      string
	SkipTags  string
}

// PlaybookArgs is the ansible-playbook command line for a target, plus the given mode flags.
func (t Target) PlaybookArgs(mode ...string) []string {
	var a []string
	if t.Inventory != "" {
		a = append(a, "-i", t.Inventory)
	}
	a = append(a, t.Playbook)
	if s := strings.TrimSpace(t.Limit); s != "" {
		a = append(a, "-l", s)
	}
	if s := strings.TrimSpace(t.Extra); s != "" {
		a = append(a, "-e", s)
	}
	if s := strings.TrimSpace(t.Tags); s != "" {
		a = append(a, "-t", s)
	}
	if s := strings.TrimSpace(t.SkipTags); s != "" {
		a = append(a, "--skip-tags", s)
	}
	return append(a, mode...)
}

// ansibleEnv: colours for the console (the log file gets the text without them), output not buffered, no .retry
// files written into the repo.
func ansibleEnv(color bool) []string {
	env := []string{"PYTHONUNBUFFERED=1", "ANSIBLE_RETRY_FILES_ENABLED=false"}
	if color {
		return append(env, "ANSIBLE_FORCE_COLOR=true", "ANSIBLE_NOCOLOR=false")
	}
	return append(env, "ANSIBLE_NOCOLOR=true", "ANSIBLE_FORCE_COLOR=false")
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

// ansible-playbook exit codes (ansible/cli/__init__.py and the TaskQueueManager).
func explainExit(code int) string {
	switch code {
	case 1:
		return "error"
	case 2:
		return "a host failed"
	case 3:
		return "a host is unreachable"
	case 4:
		return "parser error"
	case 5:
		return "bad or incomplete options"
	case 250:
		return "unexpected error"
	case 99:
		return "user interrupted"
	}
	return "exit " + strconv.Itoa(code)
}

// Proc is a running command in its own process group.
type Proc struct {
	cmd *exec.Cmd
}

// Interrupt sends SIGINT to the whole group (Ansible and its workers): Ansible stops after the current task.
func (p *Proc) Interrupt() { p.signal(syscall.SIGINT) }

// Kill ends the whole group at once.
func (p *Proc) Kill() { p.signal(syscall.SIGKILL) }

func (p *Proc) signal(s syscall.Signal) {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-p.cmd.Process.Pid, s)
}

// Stream starts a command in dir and sends every output line (stdout and stderr) to lines; done gets the exit
// error. stdin is /dev/null: a prompt (a become or vault password) fails at once instead of hanging the TUI.
func Stream(dir string, env []string, lines chan<- string, done chan<- error, name string, args ...string) (*Proc, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// a left-over child (an ssh ControlMaster, a daemon) can keep the output open after the command ended: stop
	// waiting for it after a while
	cmd.WaitDelay = 10 * time.Second
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	start := time.Now()
	if err := cmd.Start(); err != nil {
		pw.Close()
		return nil, err
	}
	lg("ansible").Info("command started", "cmd", name+" "+strings.Join(RedactArgs(args), " "), "pid", cmd.Process.Pid)
	scanned := make(chan struct{})
	n := 0
	go func() {
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			n += len(sc.Bytes())
			lines <- sc.Text()
		}
		_, _ = io.Copy(io.Discard, pr) // a line over the limit: keep draining so the command does not block
		close(scanned)
	}()
	go func() {
		err := cmd.Wait()
		pw.Close()
		<-scanned
		close(lines)
		logCmd("ansible", name, args, start, n, err)
		done <- err
	}()
	return &Proc{cmd: cmd}, nil
}

// Recap is one host line of the PLAY RECAP.
type Recap struct {
	Host                                      string
	OK, Changed, Unreachable, Failed, Skipped int
	Rescued, Ignored                          int
}

var recapRe = regexp.MustCompile(`^(\S+)\s*:\s*ok=(\d+)\s+changed=(\d+)\s+unreachable=(\d+)\s+failed=(\d+)(?:\s+skipped=(\d+))?(?:\s+rescued=(\d+))?(?:\s+ignored=(\d+))?`)

// RecapReader collects the host lines that follow "PLAY RECAP".
type RecapReader struct {
	in    bool
	Hosts []Recap
}

func (r *RecapReader) Add(line string) {
	t := strings.TrimSpace(ansi.Strip(line))
	if strings.HasPrefix(t, "PLAY RECAP") {
		r.in, r.Hosts = true, nil
		return
	}
	if !r.in {
		return
	}
	m := recapRe.FindStringSubmatch(t)
	if m == nil {
		return
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	r.Hosts = append(r.Hosts, Recap{Host: m[1], OK: n(2), Changed: n(3), Unreachable: n(4), Failed: n(5),
		Skipped: n(6), Rescued: n(7), Ignored: n(8)})
}

// Totals sums the hosts: how many changed, failed, were unreachable.
func Totals(hs []Recap) (hosts, changed, failed, unreachable int) {
	for _, h := range hs {
		hosts++
		if h.Changed > 0 {
			changed++
		}
		if h.Failed > 0 {
			failed++
		}
		if h.Unreachable > 0 {
			unreachable++
		}
	}
	return
}

// HasLint reports whether ansible-lint is installed.
func HasLint() bool {
	_, err := exec.LookPath("ansible-lint")
	return err == nil
}

// AnsibleVersion is the first line of `ansible-playbook --version`.
func AnsibleVersion(ctx context.Context, root string) string {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := cmdOutput(ctx, "ansible", root, nil, "ansible-playbook", "--version")
	if err != nil {
		return ""
	}
	l, _, _ := strings.Cut(string(out), "\n")
	return strings.TrimSpace(l)
}

// TagInfo is a tag of a playbook and how many of its listed tasks have it (0: only on a play whose tasks are not
// listed, e.g. dynamic includes).
type TagInfo struct {
	Name  string
	Tasks int
}

var tagsRe = regexp.MustCompile(`TAGS: \[([^\]]*)\]`)

// parseListTasks reads `ansible-playbook --list-tasks`: the tags of every task line (they include the tags inherited
// from the play) and of the plays.
func parseListTasks(out string) []TagInfo {
	count := map[string]int{}
	for _, l := range strings.Split(out, "\n") {
		t := strings.TrimSpace(l)
		m := tagsRe.FindStringSubmatch(t)
		if m == nil {
			continue
		}
		isPlay := strings.HasPrefix(t, "play #") || strings.HasPrefix(t, "TASK TAGS:")
		for _, tag := range strings.Split(m[1], ",") {
			tag = strings.TrimSpace(tag)
			if tag == "" {
				continue
			}
			if isPlay {
				count[tag] += 0
			} else {
				count[tag]++
			}
		}
	}
	var tags []TagInfo
	for n, c := range count {
		tags = append(tags, TagInfo{n, c})
	}
	sort.Slice(tags, func(i, j int) bool { return naturalLess(tags[i].Name, tags[j].Name) })
	return tags
}

// ListTags runs `ansible-playbook --list-tasks` (local: it reads the playbook and the inventory, connects nowhere).
func ListTags(ctx context.Context, root, inv, playbook string) ([]TagInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	args := Target{Playbook: playbook, Inventory: inv}.PlaybookArgs("--list-tasks")
	out, err := cmdOutput(ctx, "ansible", root, ansibleEnv(false), "ansible-playbook", args...)
	if err != nil {
		return nil, err
	}
	return parseListTasks(string(out)), nil
}
