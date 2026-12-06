package main

// Discover finds the playbooks of a repo: every *.yml / *.yaml at the top and in playbooks/ whose YAML is a list of
// plays (an item with hosts: or import_playbook:). Other YAML (requirements.yml, vars files) is left out.
//
// The comment block at the top of a playbook is its description. Lines in it that hold an `ansible-playbook …`
// command are offered as presets: their -l, -e, -t, --skip-tags and --check fill the run form.

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// PlaybookDir is the folder searched besides the repo top.
const PlaybookDir = "playbooks"

// maxPlaybookSize: bigger files are not read (a playbook is small; this keeps a stray dump from being parsed).
const maxPlaybookSize = 1 << 20

type Play struct {
	Name  string
	Hosts string // the hosts pattern, or "import <file>" for import_playbook
}

// Preset is an ansible-playbook command from the playbook's header comment.
type Preset struct {
	Line     string // as written, after "ansible-playbook"
	Args     string // the options without -i and the playbook file, for display
	Note     string // the comment after the command, if any
	Limit    string
	Extra    []string
	Tags     string
	SkipTags string
	Check    bool
}

type Playbook struct {
	Path    string // relative to the repo, slash-separated: playbooks/site.yml
	Name    string // file name without extension
	Desc    []string
	Plays   []Play
	Presets []Preset
	ModTime int64
}

// Discover returns the playbooks sorted by path, and errors for files that look like playbooks but do not parse.
func Discover(root string) ([]Playbook, []error) {
	var files []string
	for _, dir := range []string{root, filepath.Join(root, PlaybookDir)} {
		for _, ext := range []string{"*.yml", "*.yaml"} {
			m, _ := filepath.Glob(filepath.Join(dir, ext))
			files = append(files, m...)
		}
	}
	sort.Strings(files)
	var pbs []Playbook
	var errs []error
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil || !st.Mode().IsRegular() || st.Size() > maxPlaybookSize {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		rel, _ := filepath.Rel(root, f)
		pb, ok, err := parsePlaybook(filepath.ToSlash(rel), data)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", rel, err))
			continue
		}
		if !ok {
			lg("discover").Debug("not a playbook", "file", rel)
			continue
		}
		pb.ModTime = st.ModTime().UnixNano()
		pbs = append(pbs, pb)
	}
	return pbs, errs
}

// parsePlaybook: ok is false for YAML that is not a list of plays. A file whose first item looks like a play but
// does not parse gives an error.
func parsePlaybook(rel string, data []byte) (Playbook, bool, error) {
	pb := Playbook{Path: rel, Name: strings.TrimSuffix(strings.TrimSuffix(filepath.Base(rel), ".yml"), ".yaml")}
	var doc []map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		if bytes.Contains(data, []byte("hosts:")) && bytes.Contains(data, []byte("- ")) {
			return pb, false, fmt.Errorf("YAML: %v", err)
		}
		return pb, false, nil
	}
	if len(doc) == 0 {
		return pb, false, nil
	}
	for _, item := range doc {
		p := Play{Name: str(item["name"])}
		switch {
		case item["hosts"] != nil:
			p.Hosts = hostsPattern(item["hosts"])
		case item["import_playbook"] != nil || item["ansible.builtin.import_playbook"] != nil:
			p.Hosts = "import " + str(item["import_playbook"]) + str(item["ansible.builtin.import_playbook"])
		default:
			return pb, false, nil // a task list or something else
		}
		pb.Plays = append(pb.Plays, p)
	}
	pb.Desc, pb.Presets = parseHeader(data)
	return pb, true, nil
}

func str(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func hostsPattern(v any) string {
	if l, ok := v.([]any); ok {
		parts := make([]string, 0, len(l))
		for _, x := range l {
			parts = append(parts, str(x))
		}
		return strings.Join(parts, ",")
	}
	return str(v)
}

// parseHeader reads the comment lines at the top of the file (before the first other line).
func parseHeader(data []byte) (desc []string, presets []Preset) {
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), " \t\r")
		t := strings.TrimSpace(line)
		if t == "---" && len(desc) == 0 {
			continue
		}
		if !strings.HasPrefix(t, "#") {
			break
		}
		text := strings.TrimPrefix(strings.TrimPrefix(t, "#"), " ")
		if p, ok := parsePreset(text); ok {
			presets = append(presets, p)
			continue
		}
		desc = append(desc, text)
	}
	// one empty line at most in a row (preset lines leave gaps), none at the ends
	var d []string
	for _, l := range desc {
		if strings.TrimSpace(l) == "" && (len(d) == 0 || strings.TrimSpace(d[len(d)-1]) == "") {
			continue
		}
		d = append(d, l)
	}
	desc = d
	for len(desc) > 0 && strings.TrimSpace(desc[0]) == "" {
		desc = desc[1:]
	}
	for len(desc) > 0 && strings.TrimSpace(desc[len(desc)-1]) == "" {
		desc = desc[:len(desc)-1]
	}
	return desc, presets
}

// parsePreset reads "ansible-playbook -i inventory x.yml -l host -e a=1   # note".
func parsePreset(text string) (Preset, bool) {
	_, rest, ok := strings.Cut(text, "ansible-playbook ")
	if !ok {
		return Preset{}, false
	}
	words, cmd, note := shellWords(rest)
	p := Preset{Line: strings.TrimSpace(cmd), Note: strings.TrimSpace(note)}
	var shown []string
	for i := 0; i < len(words); i++ {
		w, start := words[i], i
		val := func() string {
			if i+1 < len(words) {
				i++
				return words[i]
			}
			return ""
		}
		flag, inline, hasInline := strings.Cut(w, "=")
		if !strings.HasPrefix(w, "--") {
			hasInline = false
			flag = w
		}
		get := func() string {
			if hasInline {
				return inline
			}
			return val()
		}
		switch flag {
		case "-l", "--limit":
			p.Limit = get()
		case "-e", "--extra-vars":
			p.Extra = append(p.Extra, get())
		case "-t", "--tags":
			p.Tags = get()
		case "--skip-tags":
			p.SkipTags = get()
		case "-C", "--check":
			p.Check = true
		case "-i", "--inventory":
			get()
			continue
		}
		if strings.HasSuffix(w, ".yml") || strings.HasSuffix(w, ".yaml") {
			continue
		}
		shown = append(shown, words[start:i+1]...)
	}
	p.Args = shellJoin(shown)
	if p.Args == "" {
		p.Args = "(no options)"
	}
	return p, true
}

// shellWords splits a command line like a POSIX shell (quotes and backslashes); an unquoted # at the start of a word
// starts a comment: cmd is the text before it, note the text after it.
func shellWords(s string) (words []string, cmd, note string) {
	var cur strings.Builder
	inWord := false
	var quote rune
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else if c == '\\' && quote == '"' && i+1 < len(rs) {
				i++
				cur.WriteRune(rs[i])
			} else {
				cur.WriteRune(c)
			}
		case c == '\'' || c == '"':
			quote, inWord = c, true
		case c == '\\' && i+1 < len(rs):
			i++
			cur.WriteRune(rs[i])
			inWord = true
		case c == ' ' || c == '\t':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		case c == '#' && !inWord:
			return words, string(rs[:i]), string(rs[i+1:])
		default:
			cur.WriteRune(c)
			inWord = true
		}
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, s, ""
}

// HostsSummary joins the hosts patterns of all plays.
func (p Playbook) HostsSummary() string {
	seen := map[string]bool{}
	var out []string
	for _, pl := range p.Plays {
		if !seen[pl.Hosts] {
			seen[pl.Hosts] = true
			out = append(out, pl.Hosts)
		}
	}
	return strings.Join(out, " · ")
}

// Fingerprint changes when a playbook is added, removed or edited.
func Fingerprint(pbs []Playbook) string {
	var b strings.Builder
	for _, p := range pbs {
		fmt.Fprintf(&b, "%s@%d;", p.Path, p.ModTime)
	}
	return b.String()
}
