package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func rowValue(r request, name string) string {
	var values []string
	for _, row := range r.rows() {
		if row.Label == name {
			values = append(values, row.Value)
		}
	}
	return strings.Join(values, " | ")
}

func TestDistinctApprovals(t *testing.T) {
	t.Setenv("OP_ACCOUNT", "")
	for _, tc := range []struct{ name, a, b string }{
		{"action", "vault user grant --vault QA --user alice --permissions allow_editing", "vault user revoke --vault QA --user alice --permissions allow_editing"},
		{"recipient", "vault user grant --vault QA --user alice --permissions allow_viewing", "vault user grant --vault QA --user bob --permissions allow_viewing"},
		{"permissions", "vault group grant --vault QA --group Demo --permissions allow_viewing", "vault group grant --vault QA --group Demo --permissions allow_viewing,allow_editing"},
		{"role", "group user grant --user alice --group Demo --role member", "group user grant --user alice --group Demo --role manager"},
		{"server", "connect vault grant --server Alpha --vault QA", "connect vault grant --server Beta --vault QA"},
		{"scope", "service-account create Demo --vault QA:read_items", "service-account create Demo --vault Beta:read_items --vault QA:read_items"},
		{"label", "item get Demo --fields label=username", "item get Demo --fields label=password"},
		{"type", "item get Demo --fields type=string", "item get Demo --fields type=concealed"},
		{"destination", "read op://QA/Demo/token --out-file alpha.txt", "read op://QA/Demo/token --out-file beta.txt"},
		{"mode", "read op://QA/Demo/token --out-file demo.txt --file-mode 0600", "read op://QA/Demo/token --out-file demo.txt --file-mode 0644"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var a, b request
			must(t, summarize(&a, strings.Fields(tc.a)))
			must(t, summarize(&b, strings.Fields(tc.b)))
			if reflect.DeepEqual(a.rows(), b.rows()) {
				t.Error("identical approval details")
			}
		})
	}
}

// Assert the actual labels and values passed to GTK, then follow the denial
// path through the log writer. No 1Password client runs in these tests.
func TestApprovalDetails(t *testing.T) {
	t.Setenv("OP_ACCOUNT", "")
	dir := t.TempDir()
	t.Chdir(dir)
	for _, tc := range []struct {
		args []string
		want map[string]string
	}{
		{[]string{"--account=demo", "vault", "user", "grant", "--vault", "QA", "--user=a@example.com", "--permissions", "allow_viewing,allow_editing"},
			map[string]string{"Command": "op vault user grant", "Target": "QA", "User": "a@example.com", "Permissions": "allow_viewing,allow_editing"}},
		{[]string{"vault", "group", "revoke", "--vault=QA", "--group", "Test team"},
			map[string]string{"Command": "op vault group revoke", "Group": "Test team", "Permissions": "Revoke all access"}},
		{[]string{"group", "user", "grant", "--group=Test", "--user=alice"},
			map[string]string{"Group": "Test", "User": "alice", "Role": "member (default)"}},
		{[]string{"connect", "group", "grant", "--group=Test", "--all-servers"},
			map[string]string{"Group": "Test", "Scope": "All current and future servers"}},
		{[]string{"connect", "vault", "revoke", "--server", "Dev", "--vault", "QA"},
			map[string]string{"Target": "QA", "Command": "op connect vault revoke", "Server": "Dev"}},
		{[]string{"service-account", "create", "Builder", "--vault", "Test team", "--vault=Deploy:read_items,write_items", "--expires-in=2h", "--can-create-vaults"},
			map[string]string{"Name": "Builder", "Vault": "Test team:read_items (default) | Deploy:read_items,write_items", "Expires in": "2h", "Create vaults": "Yes", "Target": ""}},
		{[]string{"connect", "token", "create", "Builder", "--server=Dev", "--vault", "A,r", "--vault=B,w"},
			map[string]string{"Name": "Builder", "Vault": "A,r | B,w", "Server": "Dev", "Target": ""}},
		{[]string{"item", "get", "--fields=label=username,type=concealed", "Example", "--fields", "label=API token,notesPlain"},
			map[string]string{"Fields": "label=username, type=concealed, label=API token, notesPlain"}},
		{[]string{"item", "get", "-", "--fields", "label=password"},
			map[string]string{"Fields": "label=password", "Target": "Input from stdin"}},
		{[]string{"read", "op://QA/Demo/key", "-o", "output file"},
			map[string]string{"Output file": filepath.Join(dir, "output file"), "File mode": "0600 (default)", "Warning": ""}},
		{[]string{"inject", "--in-file", "input", "--out-file=/tmp/example", "--file-mode", "0644", "-f"},
			map[string]string{"Output file": "/tmp/example", "File mode": "0644", "Warning": "Group or other users may have access | Overwrite without confirmation"}},
		{[]string{"document", "get", "Demo", "-opath.txt", "--file-mode=0600", "--force=false"},
			map[string]string{"Output file": filepath.Join(dir, "path.txt"), "File mode": "0600", "Warning": ""}},
	} {
		t.Run(strings.Join(tc.args[:2], "-"), func(t *testing.T) {
			var r request
			must(t, summarize(&r, tc.args))
			for label, want := range tc.want {
				if got := rowValue(r, label); got != want {
					t.Errorf("%s = %q, want %q", label, got, want)
				}
			}
			state := t.TempDir()
			deny := func(context.Context, *reviewBatch, config) error { return errDenied }
			code, err := handle(t.Context(), state, config{QueueSeconds: 1, ApprovalSeconds: 5}, r, tc.args, deny, nil)
			if code != 1 || !errors.Is(err, errDenied) {
				t.Fatalf("expected denial, got %v", err)
			}
			data, err := os.ReadFile(filepath.Join(state, logName))
			must(t, err)
			for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
				var e event
				must(t, json.Unmarshal(line, &e))
				if e.Command != r.Command || e.Target != r.Target {
					t.Fatal("incorrect logged command or target")
				}
				for _, k := range []string{"Details", "Options"} {
					if bytes.Contains(line, []byte(k)) {
						t.Fatal("display-only data logged")
					}
				}
			}
			for _, v := range []string{"a@example.com", "allow_viewing", "Test team", "Builder", "Deploy", "A,r", "label=", "concealed", "path.txt", "output file", "/tmp/example", "0644"} {
				if bytes.Contains(data, []byte(v)) {
					t.Errorf("display-only value %q in log", v)
				}
			}
		})
	}
}

func TestIncompleteApprovalsRefused(t *testing.T) {
	t.Setenv("OP_ACCOUNT", "")
	for _, args := range [][]string{
		{"--session", "PRIVATE", "vault", "list"},
		{"item", "get", "--session", "PRIVATE", "work"},
		{"item", "get", "--new-opt", "PRIVATE", "work"},
		{"item", "get", "--new-opt", "PRIVATE", "--fields", "label=password"},
		{"vault", "user", "grant", "--vault", "QA", "--user", "PRIVATE"},
		{"vault", "user", "revoke", "--vault=QA", "--user=PRIVATE", "--permissions="},
		{"vault", "group", "grant", "--vault=QA", "--group=PRIVATE", "--group=Other", "--permissions=allow_viewing"},
		{"group", "user", "grant", "--user=PRIVATE", "--group=Team", "--role=member\nmanager"},
		{"connect", "vault", "grant", "--server=PRIVATE"},
		{"connect", "group", "grant", "--group=PRIVATE", "--server=A", "--all-servers"},
		{"service-account", "create", "PRIVATE", "--vault=A\u202eB", "--vault=Test"},
		{"service-account", "create", "PRIVATE", "--vault=Test", "--vault="},
		{"service-account", "create", "PRIVATE", "--vault=Test:"},
		{"service-account", "create", "PRIVATE", "--vaults=Beta", "--vault=QA"},
		{"vault", "user", "grant", "--user=PRIVATE", "--group=Other", "--permissions=allow_viewing", "--vault=Demo"},
		{"vault", "user", "revoke", "--user=PRIVATE", "--permissions=allow_viewing,", "--vault=Demo"},
		{"service-account", "create", "PRIVATE", "--vault=" + strings.Repeat("x", 250), "--vault=" + strings.Repeat("y", 250)},
		{"item", "get", "Demo", "--fields", "password=PRIVATE"},
		{"item", "get", "Demo", "--fields=label=PRIVATE=extra"},
		{"item", "get", "Demo", "--fields", "label=PRIVATE,type="},
		{"item", "get", "Demo", "--fields", "label=PRIVATE\n"},
		{"read", "op://QA/Demo/key", "-oPRIVATE", "--out-file=second"},
		{"read", "op://QA/Demo/key", "--out-file", "PRIVATE", "--file-mode=bad"},
		{"read", "op://QA/Demo/key", "--out-file=PRIVATE", "--file-mode=0600", "--file-mode=0666"},
		{"read", "op://QA/Demo/key", "--out-file", "PRIVATE", "--unknown"},
		{"inject", "-o", "PRIVATE\u202e"},
		{"inject", "--out-file="},
	} {
		var r request
		err := summarize(&r, args)
		if err == nil {
			t.Errorf("incomplete request accepted: %q", args)
			continue
		}
		data, encErr := json.Marshal(r)
		must(t, encErr)
		if strings.Contains(string(data)+err.Error(), "PRIVATE") {
			t.Error("refusal disclosed a private argument")
		}
	}
}
