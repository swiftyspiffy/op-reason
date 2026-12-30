package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0700))
	must(t, os.WriteFile(path, []byte(text), 0600))
}

func TestReason(t *testing.T) {
	for _, env := range os.Environ() {
		key, _, _ := strings.Cut(env, "=")
		if strings.HasPrefix(key, "OP_") {
			t.Setenv(key, "")
		}
	}
	for _, argv := range [][]string{
		{},
		{"vault", "list"},
		{"--reason", "   ", "whoami"},
		{"--reason=why"},
		{"--reason", "foo\u202ebar", "read"},
		{"--reason", "x\ny", "read"},
		{"--reason", "x", "--session=dummy", "read"},
		{"--reason=x", "--config", "/tmp", "read"},
		{"--reason=first", "--reason=second", "read"},
		{"--reason", strings.Repeat("x", 501), "vault", "list"},
	} {
		if _, _, err := parse(argv); err == nil {
			t.Errorf("accepted %q", argv)
		}
	}
	raw := []string{"run", "--", "helper", "--reason", "child", "--help"}
	for _, prefix := range [][]string{{"--reason", " why "}, {"--reason=why"}} {
		reason, args, err := parse(append(prefix, raw...))
		must(t, err)
		if reason != "why" || !slices.Equal(args, raw) {
			t.Fatalf("changed %q: %q", reason, args)
		}
	}
	for _, name := range []string{"OP_SESSION_example", "OP_SERVICE_ACCOUNT_TOKEN", "OP_CONNECT_TOKEN", "OP_BIOMETRIC_UNLOCK_ENABLED"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, "false")
			if _, _, err := parse([]string{"--reason=x", "vault", "list"}); err == nil {
				t.Fatal("allowed alternative authentication")
			}
		})
	}
}

func TestHelp(t *testing.T) {
	for _, argv := range [][]string{
		{"--help"},
		{"--version"},
		{"help", "item"},
		{"vault", "list", "-h"},
		{"item", "template", "get", "--help"},
	} {
		if !isHelp(argv) {
			t.Errorf("missed %q", argv)
		}
	}
	for _, argv := range [][]string{
		{"run", "--", "sh", "--help"},
		{"--version", "read"},
		{"read", "op://a/b/c", "-h"},
		{"--help", "read"},
		{"read", "--help", "foo"},
		{"run", "bash", "--help"},
	} {
		if isHelp(argv) {
			t.Errorf("unsafe exemption %q", argv)
		}
	}
}

func TestSummary(t *testing.T) {
	t.Setenv("OP_ACCOUNT", "")
	for _, tc := range []struct {
		args            []string
		command, target string
	}{
		{[]string{"read", "op://Vault/Deploy/token?attribute=PRIVATE"}, "op read", "op://Vault/Deploy/token"},
		{[]string{"--account", "acct", "item", "get", "Deploy", "--fields", "token", "--vault=Work"}, "op item get", "Work / Deploy"},
		{[]string{"item", "create", "--title=PRIVATE", "field=PRIVATE"}, "op item create", ""},
		{[]string{"item", "edit", "Deploy", "password=PRIVATE"}, "op item edit", "Deploy"},
		{[]string{"item", "get", "https://example.com/?s=PRIVATE"}, "op item get", "[hidden]"},
		{[]string{"run", "--env-file", "PRIVATE", "--", "sh", "-c", "PRIVATE"}, "op run", ""},
		{[]string{"--session", "PRIVATE", "vault", "list"}, "op [unknown]", ""},
		{[]string{"item", "get", "--session", "PRIVATE", "work"}, "op item get", ""},
		{[]string{"item", "edit", "--secret-key", "PRIVATE"}, "op item edit", ""},
		{[]string{"item", "get", "--new-opt", "PRIVATE", "work"}, "op item get", ""},
		{[]string{"vault", "list", "--format=json"}, "op vault list", ""},
	} {
		var r request
		summarize(&r, tc.args)
		if r.Command != tc.command || r.Target != tc.target || strings.Contains(r.Options, "PRIVATE") {
			t.Errorf("unexpected summary: %+v", r)
		}
		raw, err := json.Marshal(r)
		must(t, err)
		if bytes.Contains(raw, []byte("PRIVATE")) {
			t.Errorf("secret in log: %s", raw)
		}
	}
}

func TestAttribution(t *testing.T) {
	for _, tc := range []struct{ agent, host, want string }{
		{"codex", "t3code", "Codex via T3 Code"},
		{"claude", "t3", "Claude Code via T3 Code"},
		{"claude", "bash", "Claude Code"},
		{"codex", "node", "Codex"},
		{"bash", "t3code", "T3 Code"},
		{"other", "bash", "Unknown"},
	} {
		dir := t.TempDir()
		for i, name := range []string{"a (b)", tc.agent, tc.host} {
			write(t, filepath.Join(dir, fmt.Sprint(i+10), "stat"), fmt.Sprintf("%d (%s) S %d 0", i+10, name, i+11))
		}
		if agent, _ := caller(dir, 10); agent != tc.want {
			t.Errorf("got %s, want %s", agent, tc.want)
		}
	}
}

func TestApproval(t *testing.T) {
	for _, tc := range []struct {
		result                string
		approvalErr, errorRun error
		exit                  int
		ran                   bool
	}{
		{"denied", errDenied, nil, 1, false},
		{"expired", context.DeadlineExceeded, nil, 124, false},
		{"prompt-error", errors.New("no display"), nil, 1, false},
		{"completed", nil, nil, 0, true},
		{"dismissed", nil, errDismissed, 1, true},
		{"failed", nil, nil, 42, true},
	} {
		t.Run(tc.result, func(t *testing.T) {
			dir := t.TempDir()
			called := 0
			approve := func(context.Context, request, time.Duration, bool) error { return tc.approvalErr }
			run := func(ctx context.Context, args []string) (int, error) { called++; return tc.exit, tc.errorRun }
			code, _ := handle(t.Context(), dir, config{5, 1, 5}, request{Reason: "test", Options: "PRIVATE"}, nil, approve, run)
			if code != tc.exit || (called == 1) != tc.ran {
				t.Fatalf("code %d calls %d", code, called)
			}
			data, err := os.ReadFile(filepath.Join(dir, logName))
			must(t, err)
			if bytes.Contains(data, []byte("PRIVATE")) {
				t.Fatal("raw options in log")
			}
			lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
			want := []string{"requested"}
			if tc.ran {
				want = append(want, "allowed")
			}
			want = append(want, tc.result)
			if len(lines) != len(want) {
				t.Fatalf("got %d events, want %v", len(lines), want)
			}
			for i, line := range lines {
				var e event
				must(t, json.Unmarshal(line, &e))
				if e.Result != want[i] || e.Reason != "test" {
					t.Fatalf("unexpected event %d: %+v", i, e)
				}
				if i < len(lines)-1 && e.Exit != nil {
					t.Fatal("intermediate event has an exit code")
				}
				if i == len(lines)-1 && (e.Exit == nil || *e.Exit != tc.exit) {
					t.Fatal("missing or incorrect final exit code")
				}
			}
		})
	}
}

func TestLocks(t *testing.T) {
	dir := t.TempDir()
	f, err := takeLock(t.Context(), dir, time.Second)
	must(t, err)
	if _, err := takeLock(t.Context(), dir, 30*time.Millisecond); err == nil {
		t.Fatal("overlapping requests")
	}
	must(t, f.Close())
	next, err := takeLock(t.Context(), dir, time.Second)
	must(t, err)
	next.Close()
}

func TestLogFailureBlocksAccess(t *testing.T) {
	dir := t.TempDir()
	must(t, os.Symlink("/dev/null", filepath.Join(dir, logName)))
	code, err := handle(t.Context(), dir, config{3, 1, 3}, request{}, nil, nil, nil)
	if err == nil || code == 0 {
		t.Fatal("logging failure ignored")
	}
}

func TestLogPermissionsAndRotation(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir, err := stateDir()
	must(t, err)
	write(t, filepath.Join(dir, logName), strings.Repeat(" ", 1<<20))
	must(t, record(dir, request{}, "completed", 0))
	for _, name := range []string{"", "log.1.jsonl", logName, "log.lock"} {
		fi, err := os.Stat(filepath.Join(dir, name))
		must(t, err)
		if fi.Mode().Perm()&0077 != 0 {
			t.Fatalf("insecure permissions for %s", name)
		}
	}
}

func TestConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "op-reason", "config.json")
	write(t, path, `{"approval_timeout_seconds":7}`)
	cfg, err := loadConfig()
	must(t, err)
	if cfg.ApprovalSeconds != 7 || cfg.QueueSeconds == 0 {
		t.Fatal(cfg)
	}
	for _, bad := range []string{`{"approval_timeout_seconds":0}`, `{"typo":1}`, `{}{}`, `{"queue_timeout_seconds":-1}`} {
		write(t, path, bad)
		if _, err := loadConfig(); err == nil {
			t.Errorf("invalid config %s", bad)
		}
	}
}

// Run the child process in a real PTY but never call 1Password in tests.
func TestIsolated(t *testing.T) {
	seen := map[int]bool{}
	for _, piped := range []bool{true, false, true} {
		var in *os.File
		data := []byte("a\x00\r\n\nb\xff")
		if piped {
			reader, writer, err := os.Pipe()
			must(t, err)
			defer reader.Close()
			_, err = writer.Write(data)
			must(t, err)
			writer.Close()
			in = reader
		}
		var out, diag bytes.Buffer
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", `
            test -c /dev/tty && test -r /dev/tty || exit 7
            if test -t 0; then printf 'a\000\r\n\nb\377'; else cat; fi
            echo diagnostic >&2
            exit 42`)
		code, err := isolated(t.Context(), cmd, in, &out, &diag)
		must(t, err)
		if code != 42 || !bytes.Equal(out.Bytes(), data) || diag.String() != "diagnostic\n" {
			t.Fatalf("code=%d out=%q stderr=%q", code, out.Bytes(), diag.Bytes())
		}
		if seen[cmd.Process.Pid] {
			t.Fatal("reused session")
		}
		seen[cmd.Process.Pid] = true
	}
}

func TestSessionLeader(t *testing.T) {
	for _, in := range []*os.File{nil, os.Stdin} {
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", `ps -o sid=,tty= -p $$`)
		var out bytes.Buffer
		code, err := isolated(t.Context(), cmd, in, &out, os.Stderr)
		must(t, err)
		fields := strings.Fields(out.String())
		if code != 0 || len(fields) != 2 || fields[0] != fmt.Sprint(cmd.Process.Pid) || !strings.HasPrefix(fields[1], "pts/") {
			t.Fatal(out.String())
		}
	}
}

func TestTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sleep", "10")
	start := time.Now()
	_, err := isolated(ctx, cmd, nil, os.Stdout, os.Stderr)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 2*time.Second {
		t.Fatalf("cancellation: %v", err)
	}
	if cmd.Process != nil && !errors.Is(unix.Kill(cmd.Process.Pid, 0), unix.ESRCH) {
		t.Fatal("child survived")
	}
}
