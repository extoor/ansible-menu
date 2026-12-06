package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestParseLogSpec(t *testing.T) {
	s, err := ParseLogSpec("warn, ansible=debug")
	if err != nil || s.Level("main") != slog.LevelWarn || s.Level("ansible") != slog.LevelDebug || s.String() != "warn,ansible=debug" {
		t.Fatalf("%+v %v", s, err)
	}
	for _, bad := range []string{"loud", "info,info", "info,nope=debug"} {
		if _, err := ParseLogSpec(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestLoggingLevels(t *testing.T) {
	var b bytes.Buffer
	s, _ := ParseLogSpec("warn,ansible=debug")
	if err := SetupLogging(&b, s, "json"); err != nil {
		t.Fatal(err)
	}
	lg("main").Info("hidden")
	lg("ansible").Debug("shown", "cmd", strings.Join(RedactArgs([]string{"-e", "vault_password=x"}), " "))
	out := b.String()
	if strings.Contains(out, "hidden") || !strings.Contains(out, `"component":"ansible"`) || strings.Contains(out, "=x") {
		t.Errorf("log: %s", out)
	}
	if err := SetupLogging(&b, s, "xml"); err == nil {
		t.Error("bad format accepted")
	}
}
