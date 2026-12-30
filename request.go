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
	ID         string   `json:"id"`
	Agent      string   `json:"agent"`
	PID        int      `json:"pid"`
	Project    string   `json:"project"`
	Branch     string   `json:"branch,omitempty"`
	Reason     string   `json:"reason,omitempty"`
	Command    string   `json:"command"`
	Target     string   `json:"target,omitempty"`
	FromVault  string   `json:"-"`
	ToVault    string   `json:"-"`
	Recipients string   `json:"-"`
	Options    string   `json:"-"`
	Details    []detail `json:"-"`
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

// Keep positional arguments separate from option values. Only the command
// allowlist and recognized targets may feed the persistent request fields.
type arguments struct {
	words, options []string
	flags          reviewFlags
	unknown        bool
}

func scanArguments(args []string) arguments {
	a := arguments{flags: make(reviewFlags)}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if len(a.words) > 0 && a.words[0] == "run" {
				if i+1 < len(args) {
					a.options = append(a.options, "Program "+identifier(args[i+1]), "Other arguments hidden")
				}
			} else {
				a.words = append(a.words, args[i+1:]...)
			}
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			a.words = append(a.words, arg)
			continue
		}
		flag, v, attached := strings.Cut(arg, "=")
		// Short filename options accept -oPATH and -iPATH.
		if len(arg) > 2 && (arg[:2] == "-o" || arg[:2] == "-i") && arg[2] != '=' {
			flag, v, attached = arg[:2], arg[2:], true
		}
		switch flag {
		case "-o":
			flag = "--out-file"
		case "-f":
			flag = "--force"
		}
		switch flag {
		case "--current-vault", "--destination-vault", "--emails", "--expires-in",
			"--server", "--role", "--permissions", "--vaults", "--vault", "--fields", "--out-file", "--file-mode", "--group", "--user",
			"--account", "--format", "--encoding", "--environment", "--in-file", "-i", "--env-file", "--template", "--category", "--title", "--url", "--tags":
			if !attached && i+1 < len(args) {
				i++
				v = args[i]
			}
			switch flag {
			case "--emails":
				a.flags[flag] = append(a.flags[flag], strings.Split(v, ",")...)
			case "--account", "--format", "--encoding", "--environment":
				a.options = append(a.options, flag+" "+identifier(v))
			case "--in-file", "-i", "--env-file", "--template", "--category", "--title", "--url", "--tags":
				a.options = append(a.options, flag+" [hidden]")
			default:
				a.flags[flag] = append(a.flags[flag], v)
			}
		case "--view-once", "--reveal", "--otp", "--no-masking", "--force", "--no-newline", "-n", "--dry-run",
			"--can-create-vaults", "--all-servers", "--no-input", "--raw", "--no-warning", "--strict",
			"--include-archive", "--share-link", "--generate-password", "--no-color", "--iso-timestamps", "--cache", "--archive", "--all":
			value := "true"
			if attached {
				enabled, err := strconv.ParseBool(v)
				if err != nil {
					a.unknown = true
					continue
				}
				value = strconv.FormatBool(enabled)
			}
			if flag == "--force" || flag == "--can-create-vaults" || flag == "--all-servers" {
				a.flags[flag] = append(a.flags[flag], value)
			}
			if flag != "--can-create-vaults" && flag != "--all-servers" {
				if attached {
					flag += "=" + value
				}
				a.options = append(a.options, flag)
			}
		default:
			// An unknown flag may consume the next word. Never infer a target
			// from the value of a secret or future CLI option.
			a.unknown = true
			if !attached {
				return a
			}
		}
	}
	return a
}

func commandWords(words []string) (string, []string) {
	if len(words) == 0 || !isVerb(words[0]) {
		return "op [unknown]", nil
	}
	n := 1
	switch words[0] {
	case "read", "run", "inject", "whoami", "signin", "signout", "update":
	default:
		if len(words) > 1 {
			if !isVerb(words[1]) {
				return "op " + words[0] + " [unknown]", nil
			}
			n = 2
			switch words[0] + " " + words[1] {
			case "item template", "vault user", "vault group", "group user", "connect vault", "connect group", "connect token", "connect server":
				if len(words) > 2 && isVerb(words[2]) {
					n = 3
				}
			}
		}
	}
	return "op " + strings.Join(words[:n], " "), words[n:]
}

func summarize(r *request, args []string) error {
	a := scanArguments(args)
	f := a.flags
	command, pos := commandWords(a.words)
	r.Command = command
	creation := command == "op service-account create" || command == "op connect token create" || command == "op connect server create"
	access := strings.HasSuffix(command, " grant") || strings.HasSuffix(command, " revoke")
	move := command == "op item move" || command == "op item mv"
	share := command == "op item share"
	export := f["--out-file"] != nil || f["--file-mode"] != nil
	selecting := f["--fields"] != nil
	// A partially parsed operation must never conceal an action or scope.
	if a.unknown {
		switch command {
		case "op [unknown]", "op item", "op item get", "op item template", "op item template get", "op document", "op document get",
			"op read", "op inject", "op service-account", "op vault", "op group", "op vault user", "op vault group",
			"op group user", "op connect", "op connect vault", "op connect group", "op connect token", "op connect server":
			return errIncomplete
		}
		if access || creation || move || share || export || selecting {
			return errIncomplete
		}
	}
	if err := f.validate(creation); err != nil {
		return err
	}
	var first string
	if len(pos) > 0 {
		first = pos[0]
	}
	hidden := a.unknown || strings.Contains(command, "[unknown]")
	// A service account's entire scope belongs only in the window.
	if !creation {
		r.Target = f.get("--vault")
		if !access {
			for _, key := range []string{"--user", "--group", "--role", "--permissions", "--server", "--vaults"} {
				if f[key] != nil {
					a.options = append(a.options, key+" [hidden]")
				}
			}
		}
		if v := f.get("--expires-in"); v != "" {
			a.options = append(a.options, "--expires-in "+v)
		}
	}
	switch command {
	case "op read":
		if strings.HasPrefix(first, "op://") {
			ref, _, _ := strings.Cut(first, "?")
			ref, _, _ = strings.Cut(ref, "#")
			if strings.Contains(ref, "=") {
				ref = "[hidden]"
			}
			r.Target = safe(ref)
			hidden = hidden || ref != first || len(pos) > 1
		} else {
			hidden = true
		}
	case "op item get", "op item edit", "op item delete", "op item rm", "op item move", "op item mv", "op item share",
		"op document get", "op document edit", "op document delete", "op document rm",
		"op vault get", "op vault edit", "op vault delete", "op vault rm":
		if first != "" {
			target := identifier(first)
			if first == "-" {
				target = "Input from stdin"
			}
			if r.Target != "" {
				target = r.Target + " / " + target
			}
			r.Target = target
		}
		hidden = hidden || len(pos) > 1
	default:
		hidden = hidden || len(pos) > 0 && !creation
	}
	if account := os.Getenv("OP_ACCOUNT"); account != "" && !strings.Contains(strings.Join(a.options, " "), "--account ") {
		a.options = append(a.options, "Account "+identifier(account))
	}
	if hidden {
		a.options = append(a.options, "Other arguments hidden")
	}
	r.Options = safe(strings.Join(a.options, "   ·   "))
	if (creation || access || move || share || selecting) && (hidden || strings.Contains(r.Options, "[hidden]")) {
		return errIncomplete
	}

	switch {
	case move:
		if !visibleIdentifier(first) || f.get("--destination-vault") == "" || f["--emails"] != nil {
			return errors.New("cannot safely display this move. Use an item name or ID and one --destination-vault")
		}
		r.add("From vault", f.get("--current-vault"))
		r.add("To vault", f.get("--destination-vault"))
	case share:
		if !visibleIdentifier(first) || f["--current-vault"] != nil || f["--destination-vault"] != nil {
			return errors.New("cannot safely display this share. Use an item name or ID and supported sharing flags")
		}
		recipients, err := shareRecipients(f["--emails"])
		if err != nil {
			return err
		}
		r.add("Recipients", recipients)
	case access:
		if err := r.access(f); err != nil {
			return err
		}
	case creation:
		if len(pos) != 1 {
			return errIncomplete
		}
		if err := r.creation(first, f); err != nil {
			return err
		}
	case selecting:
		if command != "op item get" {
			return errIncomplete
		}
		if err := r.fields(f["--fields"]); err != nil {
			return err
		}
	}
	if export {
		if err := r.export(f); err != nil {
			return err
		}
	}
	total := 0
	for _, d := range r.Details {
		total += utf8.RuneCountInString(d.value)
	}
	if total > 500 {
		return errors.New("approval details exceed the 500-character limit")
	}
	return nil
}
