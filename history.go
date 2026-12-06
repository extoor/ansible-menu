package main

// History of runs: one JSON line per finished run in <logs>/history.jsonl (owner-only). Times are stored in RFC 3339
// with the offset and shown in the local zone. Extra vars are stored redacted.

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const historyFile = "history.jsonl"

// maxHistoryRead: only the end of a big history file is read.
const maxHistoryRead = 2 << 20

type HistoryEntry struct {
	Time        time.Time `json:"time"`
	Playbook    string    `json:"playbook"`
	Mode        string    `json:"mode"`
	Limit       string    `json:"limit,omitempty"`
	Extra       string    `json:"extra_vars,omitempty"`
	Tags        string    `json:"tags,omitempty"`
	SkipTags    string    `json:"skip_tags,omitempty"`
	Result      string    `json:"result"` // ok, failed, aborted, cancelled
	Duration    string    `json:"duration"`
	Hosts       int       `json:"hosts"`
	Changed     int       `json:"changed"`
	Failed      int       `json:"failed"`
	Unreachable int       `json:"unreachable"`
	Log         string    `json:"log"`
}

// AppendHistory adds an entry; the folder and the file are readable by the owner only.
func AppendHistory(dir string, e HistoryEntry) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, historyFile), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	b, err := json.Marshal(e)
	if err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ReadHistory returns the entries, newest first; bad lines are skipped.
func ReadHistory(dir string) []HistoryEntry {
	f, err := os.Open(filepath.Join(dir, historyFile))
	if err != nil {
		return nil
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > maxHistoryRead {
		_, _ = f.Seek(st.Size()-maxHistoryRead, 0)
	}
	var out []HistoryEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var e HistoryEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Playbook != "" {
			out = append(out, e)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// For returns the newest n entries of one playbook.
func historyFor(h []HistoryEntry, playbook string, n int) []HistoryEntry {
	var out []HistoryEntry
	for _, e := range h {
		if e.Playbook == playbook {
			out = append(out, e)
			if len(out) == n {
				break
			}
		}
	}
	return out
}
