package main

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type request struct {
	ID         string `json:"id"`
	Agent      string `json:"agent"`
	PID        int    `json:"pid"`
	Project    string `json:"project"`
	Branch     string `json:"branch,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Command    string `json:"command"`
	Target     string `json:"target,omitempty"`
	FromVault  string `json:"-"`
	ToVault    string `json:"-"`
	Recipients string `json:"-"`
	Options    string `json:"-"`
}

func plain(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return !unicode.IsPrint(r) || unicode.Is(unicode.Cf, r)
	})
}

func safe(s string) string {
	if !plain(s) || utf8.RuneCountInString(s) > 500 {
		return "[hidden]"
	}
	return s
}

func describe(reason string, args []string) (request, error) {
	r := request{ID: rand.Text()[:12], Reason: reason}
	r.Agent, r.PID = caller("/proc", os.Getppid())
	r.Project, r.Branch = project()
	err := summarize(&r, args)
	return r, err
}

// Process names describe the observed lineage, not a verified identity.
func caller(root string, parent int) (string, int) {
	agent, pid := "", parent
	host := 0
	for p, n := parent, 0; p > 1 && n < 48; n++ {
		b, err := os.ReadFile(filepath.Join(root, strconv.Itoa(p), "stat"))
		if err != nil {
			break
		}
		row := string(b)
		l, r := strings.IndexByte(row, '('), strings.LastIndexByte(row, ')')
		if l < 0 || r <= l {
			break
		}
		name := strings.ToLower(row[l+1 : r])
		switch name {
		case "codex", "codex-linux-x64", "codex-linux-arm":
			if agent == "" {
				agent, pid = "Codex", p
			}
		case "claude", "claude-code":
			if agent == "" {
				agent, pid = "Claude Code", p
			}
		case "t3code", "t3 code", "t3":
			if host == 0 {
				host = p
			}
		}
		fields := strings.Fields(row[r+1:])
		if len(fields) < 2 {
			break
		}
		p, _ = strconv.Atoi(fields[1])
	}
	if host != 0 {
		if agent == "" {
			return "T3 Code", host
		}
		agent += " via T3 Code"
	}
	if agent == "" {
		agent = "Unknown"
	}
	return agent, pid
}

func project() (string, string) {
	cwd, err := os.Getwd()
	if err != nil {
		return "Unknown", ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/git", "--no-pager", "rev-parse", "--show-toplevel", "--abbrev-ref", "HEAD")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "GIT_OPTIONAL_LOCKS=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	if b, err := cmd.Output(); err == nil {
		lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		if len(lines) == 2 {
			return safe(filepath.Base(lines[0])), safe(lines[1])
		}
	}
	return safe(filepath.Base(cwd)), ""
}

// Only known commands and identifiers can enter the log. Never join arbitrary arguments.
func isVerb(s string) bool {
	switch s {
	case "account", "connect", "document", "environment", "events-api", "group", "item", "plugin", "provisioning", "service-account", "user", "vault",
		"read", "inject", "run", "whoami", "signin", "signout", "update", "completion",
		"get", "list", "ls", "create", "edit", "delete", "rm", "move", "mv", "share", "template", "grant", "revoke", "remove", "add",
		"enable", "disable", "recover", "suspend", "reactivate", "confirm", "report", "version", "rotate", "token",
		"server", "client", "shell", "inspect", "init", "clear", "configure", "deprovision", "provision",
		"bash", "zsh", "fish", "powershell":
		return true
	}
	return false
}

func identifier(s string) string {
	if strings.ContainsAny(s, "=?#\r\n") || strings.Contains(s, "://") || strings.HasPrefix(s, "-") {
		return "[hidden]"
	}
	return safe(s)
}

func visibleIdentifier(s string) bool {
	return s != "" && s == strings.TrimSpace(s) && identifier(s) != "[hidden]"
}

// Keep repeated --emails flags in order. Only an absent flag means an open link.
func shareRecipients(addresses []string) (string, error) {
	if len(addresses) == 0 {
		return "Anyone with the link", nil
	}
	for _, address := range addresses {
		if !visibleIdentifier(address) || !strings.Contains(address, "@") || strings.ContainsAny(address, " \"") {
			return "", errors.New("cannot safely display --emails. Use plain email addresses separated by commas")
		}
	}
	list := strings.Join(addresses, ", ")
	if safe(list) == "[hidden]" {
		return "", errors.New("recipient list exceeds the 500-character approval limit")
	}
	return list, nil
}

func summarize(r *request, args []string) error {
	var words, opts, emails []string
	var hidden bool
	var vault, item, from, to string
argsLoop:
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			if i+1 < len(args) && len(words) > 0 && words[0] == "run" {
				opts = append(opts, "Program "+identifier(args[i+1]))
			}
			hidden = i+1 < len(args) || hidden
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flag, v, attached := strings.Cut(a, "=")
			switch flag {
			case "--current-vault", "--destination-vault", "--emails", "--expires-in",
				"--vault", "--fields", "--account", "--format", "--encoding", "--out-file", "-o", "--in-file", "-i",
				"--env-file", "--environment", "--template", "--category", "--file-mode", "--title", "--url", "--tags", "--group", "--user":
				if !attached && i+1 < len(args) {
					i++
					v = args[i]
				}
				switch flag {
				case "--current-vault":
					hidden = hidden || from != "" || !visibleIdentifier(v)
					from = identifier(v)
				case "--destination-vault":
					hidden = hidden || to != "" || !visibleIdentifier(v)
					to = identifier(v)
				case "--emails":
					emails = append(emails, strings.Split(v, ",")...)
				case "--vault":
					hidden = hidden || vault != "" || !visibleIdentifier(v)
					vault = identifier(v)
				case "--fields", "--account", "--format", "--encoding", "--environment", "--expires-in":
					hidden = hidden || v == ""
					opts = append(opts, flag+" "+identifier(v))
				default:
					opts = append(opts, flag+" [hidden]")
				}
			case "--view-once", "--reveal", "--otp", "--no-masking", "--force", "-f", "--no-newline", "-n", "--dry-run",
				"--include-archive", "--share-link", "--generate-password", "--no-color", "--iso-timestamps", "--cache", "--archive", "--all":
				if attached {
					if b, err := strconv.ParseBool(v); err == nil {
						flag += "=" + strconv.FormatBool(b)
					} else {
						hidden = true
					}
				}
				opts = append(opts, flag)
			default:
				// An unknown option may consume the next word. Never infer a
				// target name from the value of a secret or future CLI option.
				hidden = true
				if !attached {
					break argsLoop
				}
			}
			continue
		}
		if len(words) == 0 {
			if !isVerb(a) {
				words = append(words, "[unknown]")
				hidden = true
				break
			}
			words = append(words, a)
			continue
		}
		if len(words) == 1 {
			switch words[0] {
			case "read":
				if strings.HasPrefix(a, "op://") && r.Target == "" {
					ref, _, _ := strings.Cut(a, "?")
					ref, _, _ = strings.Cut(ref, "#")
					if strings.Contains(ref, "=") {
						ref = "[hidden]"
					}
					r.Target = safe(ref)
					if ref != a {
						hidden = true
					}
				} else {
					hidden = true
				}
				continue
			case "run", "inject", "whoami", "signin", "signout", "update":
				hidden = true
				continue
			}
			if isVerb(a) {
				words = append(words, a)
			} else {
				words = append(words, "[unknown]")
				hidden = true
				break
			}
			continue
		}
		if len(words) == 2 && words[1] == "template" && isVerb(a) {
			words = append(words, a)
			continue
		}
		switch words[1] {
		case "get", "edit", "delete", "rm", "move", "mv", "share":
			if item == "" && (words[0] == "item" || words[0] == "document" || words[0] == "vault") {
				item = identifier(a)
				hidden = hidden || a == ""
				if a == "-" {
					item = "Input from stdin"
					hidden = true
				}
				continue
			}
		}
		hidden = true
	}
	if item != "" {
		r.Target = item
		if vault != "" {
			r.Target = vault + " / " + item
		}
	} else if r.Target == "" {
		r.Target = vault
	}
	if account := os.Getenv("OP_ACCOUNT"); account != "" && !strings.Contains(strings.Join(opts, " "), "--account ") {
		opts = append(opts, "Account "+identifier(account))
	}
	if hidden {
		opts = append(opts, "Other arguments hidden")
	}
	if len(words) == 0 {
		words = []string{"[unknown]"}
	}
	r.Command = "op " + strings.Join(words, " ")
	r.Options = safe(strings.Join(opts, "   ·   "))

	// A partial summary is unsafe when the command changes who can see an item.
	incomplete := hidden || !visibleIdentifier(item) || strings.Contains(r.Options, "[hidden]")
	switch r.Command {
	case "op item move", "op item mv":
		if incomplete || to == "" || len(emails) != 0 {
			return errors.New("cannot safely display this move. Use an item name or ID and one --destination-vault")
		}
		r.FromVault, r.ToVault = from, to
	case "op item share":
		if incomplete || from != "" || to != "" {
			return errors.New("cannot safely display this share. Use an item name or ID and supported sharing flags")
		}
		var err error
		r.Recipients, err = shareRecipients(emails)
		return err
	}
	return nil
}
