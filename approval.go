package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Details are shown only in the local window. Never include the original flag
// values or a formatting error containing them in a log or refusal.
type detail struct {
	label, value string
}

func (r request) rows() []detail {
	project := r.Project
	if r.Branch != "" {
		project += "  ·  " + r.Branch
	}
	rows := []detail{{"Command", r.Command}, {"Target", r.Target}}
	rows = append(rows, r.Details...)
	return append(rows, detail{"Options", r.Options}, detail{"Project", project})
}

func (r *request) add(label, value string) {
	if value != "" {
		r.Details = append(r.Details, detail{label, value})
	}
}

var errIncomplete = errors.New("cannot show complete approval details. Check for missing, repeated, unsupported or unsafe arguments")

type reviewFlags map[string][]string

func (f reviewFlags) get(key string) string {
	if len(f[key]) == 1 {
		return f[key][0]
	}
	return ""
}

// The only repeatable flags here are lists. Reject ambiguous scalar values
// instead of guessing which one the CLI will use.
func (f reviewFlags) validate(multiVault bool) error {
	for key, values := range f {
		if key == "--fields" || key == "--emails" {
			continue // Lists are validated separately.
		}
		if len(values) > 1 && !(multiVault && key == "--vault") && key != "--vaults" {
			return errIncomplete
		}
		for _, v := range values {
			if !visibleIdentifier(v) {
				return errIncomplete
			}
		}
	}
	return nil
}

func (r *request) access(f reviewFlags) error {
	user, group, server := f.get("--user"), f.get("--group"), f.get("--server")
	vault := f.get("--vault")
	revoke := strings.HasSuffix(r.Command, " revoke")
	switch r.Command {
	case "op vault user grant", "op vault user revoke", "op vault group grant", "op vault group revoke":
		byUser := strings.HasPrefix(r.Command, "op vault user ")
		if vault == "" || (byUser && (user == "" || group != "")) ||
			(!byUser && (group == "" || user != "")) {
			return errIncomplete
		}
		r.add("User", user)
		r.add("Group", group)
		permissions := f.get("--permissions")
		if permissions == "" {
			if !revoke {
				return errors.New("specify --permissions so the vault grant can be reviewed")
			}
			permissions = "Revoke all access"
		} else {
			for _, permission := range strings.Split(permissions, ",") {
				if !visibleIdentifier(permission) {
					return errIncomplete
				}
			}
		}
		r.add("Permissions", permissions)
	case "op group user grant", "op group user revoke":
		if group == "" || user == "" {
			return errIncomplete
		}
		r.add("User", user)
		r.add("Group", group)
		if !revoke {
			role := f.get("--role")
			switch role {
			case "":
				role = "member (default)"
			case "member", "manager":
			default:
				return errIncomplete
			}
			r.add("Role", role)
		}
	case "op connect vault grant", "op connect vault revoke":
		if vault == "" || server == "" {
			return errIncomplete
		}
		r.add("Server", server)
	case "op connect group grant", "op connect group revoke":
		all := f.get("--all-servers") == "true"
		if group == "" || (all && server != "") {
			return errIncomplete
		}
		r.add("Group", group)
		switch {
		case all:
			r.add("Scope", "All current and future servers")
		case server != "":
			r.add("Server", server)
		default:
			r.add("Scope", "Secrets Automation managers")
		}
	default:
		return errIncomplete
	}
	return nil
}

func (r *request) creation(name string, f reviewFlags) error {
	if !visibleIdentifier(name) || (r.Command == "op connect server create" && f["--vault"] != nil) ||
		(r.Command != "op connect server create" && f["--vaults"] != nil) {
		return errIncomplete
	}
	r.add("Name", name)
	scopes := f["--vault"]
	switch r.Command {
	case "op service-account create":
		permission := "No"
		if f.get("--can-create-vaults") == "true" {
			permission = "Yes"
		}
		r.add("Create vaults", permission)
	case "op connect token create":
		if f.get("--server") == "" {
			return errIncomplete
		}
		r.add("Server", f.get("--server"))
	case "op connect server create":
		scopes = f["--vaults"]
	}
	if r.Command != "op connect server create" {
		expiry := f.get("--expires-in")
		if expiry == "" {
			expiry = "Not specified"
		}
		r.add("Expires in", expiry)
	}
	if len(scopes) == 0 {
		r.add("Vaults", "None specified")
	}
	for _, scope := range scopes {
		if r.Command == "op service-account create" {
			vault, permissions, explicit := strings.Cut(scope, ":")
			if !explicit {
				scope += ":read_items (default)"
			} else if !visibleIdentifier(vault) || !visibleIdentifier(permissions) {
				return errIncomplete
			}
		}
		r.add("Vault", scope)
	}
	return nil
}

func (r *request) fields(values []string) error {
	var selectors []string
	for _, v := range values {
		for _, selector := range strings.Split(v, ",") {
			name := selector
			if key, value, ok := strings.Cut(selector, "="); ok {
				if key != "label" && key != "type" {
					return errIncomplete
				}
				name = value
			}
			if !visibleIdentifier(name) || strings.Contains(name, `"`) {
				return errIncomplete
			}
			selectors = append(selectors, selector)
		}
	}
	r.add("Fields", strings.Join(selectors, ", "))
	return nil
}

func (r *request) export(f reviewFlags) error {
	path := f.get("--out-file")
	if path == "" {
		return errors.New("specify --out-file when setting --file-mode")
	}
	if !filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err != nil {
			return errIncomplete
		}
		// Preserve literal .. components. Cleaning them could misrepresent a symlink.
		path = strings.TrimSuffix(cwd, "/") + "/" + path
	}
	if !visibleIdentifier(path) {
		return errIncomplete
	}
	r.add("Output file", path)
	mode := f.get("--file-mode")
	if mode == "" {
		r.add("File mode", "0600 (default)")
	} else {
		bits, err := strconv.ParseUint(mode, 8, 9)
		if err != nil || (len(mode) != 3 && len(mode) != 4) {
			return errors.New("use an octal --file-mode such as 0600")
		}
		r.add("File mode", mode)
		if bits&0077 != 0 {
			r.add("Warning", "Group or other users may have access")
		}
	}
	if f.get("--force") == "true" {
		r.add("Warning", "Overwrite without confirmation")
	}
	return nil
}
