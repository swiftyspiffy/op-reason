// op-reason adds a local approval step and an isolated terminal to the Linux 1Password CLI.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const opPath = "/usr/bin/op"
const version = "0.2.1"

const usage = `op-reason — approve one 1Password CLI request at a time

  op --reason "Check which vaults are available" vault list >/dev/null
  op --reason "Check the staging token is readable" read op://Staging/Deployment/token >/dev/null
  op-reason --log [--json]
  op-reason --demo [queue] [notification|dialog]
  op-reason --version

By default, select Review request in the desktop notification to open
the approval window. Set approval_mode to "dialog" to open it immediately.

Put --reason before the op command. Reasons and target names are logged.
Never include secrets in the reason or arguments. Use pipes for secret values.
`

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	code, err := cli(ctx, filepath.Base(os.Args[0]), os.Args[1:])
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "op-reason:", err)
	}
	os.Exit(code)
}

func cli(ctx context.Context, name string, args []string) (int, error) {
	if name == "op-reason-log" {
		args = append([]string{"--log"}, args...)
	}
	if len(args) == 0 || (name != "op" && len(args) == 1 && (args[0] == "-h" || args[0] == "--help")) {
		fmt.Print(usage)
		return 0, nil
	}
	if name != "op" && len(args) == 1 && args[0] == "--version" {
		fmt.Println("op-reason", version)
		return 0, nil
	}
	if isHelp(args) {
		// Only literal, non-operational CLI help/version commands get here.
		return 1, syscall.Exec(opPath, append([]string{opPath}, args...), os.Environ())
	}
	if args[0] == "--log" {
		if len(args) > 2 || (len(args) == 2 && args[1] != "--json") {
			return 2, errors.New("usage: op-reason --log [--json]")
		}
		if err := showLog(len(args) == 2); err != nil {
			return 1, err
		}
		return 0, nil
	}
	cfg, err := loadConfig()
	if err != nil {
		return 1, err
	}
	if args[0] == "--demo" {
		options := args[1:]
		queue := len(options) > 0 && options[0] == "queue"
		if queue {
			options = options[1:]
		}
		if len(options) == 1 {
			cfg.ApprovalMode = options[0]
		}
		if len(options) > 1 || !cfg.validMode() {
			return 2, errors.New("usage: op-reason --demo [queue] [notification|dialog]")
		}
		if queue {
			err = previewQueue(ctx, cfg)
		} else {
			// Keep previews independent of the real project and process tree.
			err = ask(ctx, request{
				Agent:   "Codex",
				PID:     4182,
				Project: "example-api",
				Branch:  "main",
				Reason:  "Read the deploy token to restart the staging API",
				Command: "op read",
				Target:  "op://Staging/Deployment/token",
			}, cfg, true)
		}
		switch {
		case errors.Is(err, errDenied):
			fmt.Println("Preview closed. No 1Password command was run.")
		case errors.Is(err, context.DeadlineExceeded):
			fmt.Println("Preview timed out. No 1Password command was run.")
		case err != nil:
			return 1, err
		default:
			fmt.Println("Preview approved. No 1Password command was run.")
		}
		return 0, nil
	}
	reason, raw, problem := parse(args)
	r, summaryErr := describe(reason, raw)
	if problem == nil {
		problem = summaryErr
	}
	dir, err := stateDir()
	if err != nil {
		return 1, err
	}
	if problem != nil {
		if err := record(dir, r, "refused", 2); err != nil {
			return 1, err
		}
		return 2, problem
	}
	return handle(ctx, dir, cfg, r, raw, ask, execute)
}

type prompt func(context.Context, request, config, bool) error
type runner func(context.Context, []string) (int, error)

func handle(ctx context.Context, dir string, cfg config, r request, args []string, approve prompt, run runner) (int, error) {
	finish := func(result string, code int, err error) (int, error) {
		if logErr := record(dir, r, result, code); logErr != nil {
			if code == 0 {
				code = 1
			}
			return code, errors.Join(err, logErr)
		}
		return code, err
	}
	lock, err := takeLock(ctx, dir, cfg.queueTimeout())
	if err != nil {
		if ctx.Err() != nil {
			return finish("interrupted", 130, ctx.Err())
		}
		return finish("queue-error", 75, err)
	}
	defer lock.Close()
	if err = record(dir, r, "requested", -1); err != nil {
		return 1, err
	}
	err = approve(ctx, r, cfg, false)
	switch {
	case ctx.Err() != nil:
		return finish("interrupted", 130, ctx.Err())
	case errors.Is(err, errDenied):
		return finish("denied", 1, err)
	case errors.Is(err, context.DeadlineExceeded):
		return finish("expired", 124, errors.New("approval timed out"))
	case err != nil:
		return finish("prompt-error", 1, err)
	}
	if err = record(dir, r, "allowed", -1); err != nil {
		return 1, err
	}
	ctxRun, cancel := context.WithTimeout(ctx, time.Duration(cfg.CommandSeconds)*time.Second)
	defer cancel()
	code, err := run(ctxRun, args)
	switch {
	case ctx.Err() != nil:
		return finish("interrupted", 130, ctx.Err())
	case ctxRun.Err() != nil:
		return finish("timed-out", 124, errors.New("op timed out"))
	case errors.Is(err, errDismissed):
		return finish("dismissed", code, nil)
	case code != 0 || err != nil:
		return finish("failed", code, err)
	default:
		return finish("completed", 0, nil)
	}
}

// Do not look for --help anywhere in a command. It can be an argument to a subprocess.
func isHelp(args []string) bool {
	if len(args) == 0 {
		return false
	}
	if len(args) == 1 && (args[0] == "--version" || args[0] == "-v") {
		return true
	}
	words := args[:len(args)-1]
	if args[0] == "run" && len(args) > 2 {
		return false
	}
	if args[0] == "help" {
		words = args[1:]
	} else if last := args[len(args)-1]; last != "-h" && last != "--help" {
		return false
	}
	for _, word := range words {
		if !isVerb(word) {
			return false
		}
	}
	return true
}

func parse(args []string) (string, []string, error) {
	var why string
	switch {
	case len(args) >= 2 && args[0] == "--reason":
		why, args = args[1], args[2:]
	case len(args) > 0 && strings.HasPrefix(args[0], "--reason="):
		why, args = strings.TrimPrefix(args[0], "--reason="), args[1:]
	}
	why = strings.TrimSpace(why)
	if why == "" || len(args) == 0 {
		return "", args, errors.New(`a reason and command are required. Example: op --reason "Check available vaults" vault list`)
	}
	if !plain(why) || len([]rune(why)) > 500 {
		return "", args, errors.New("use a single line of visible text up to 500 characters for the reason")
	}
	for _, e := range os.Environ() {
		key, value, _ := strings.Cut(e, "=")
		if value == "" {
			continue
		}
		if key == "OP_SESSION" || strings.HasPrefix(key, "OP_SESSION_") ||
			key == "OP_SERVICE_ACCOUNT_TOKEN" || key == "OP_CONNECT_HOST" || key == "OP_CONNECT_TOKEN" ||
			(key == "OP_BIOMETRIC_UNLOCK_ENABLED" && !strings.EqualFold(value, "true")) {
			return why, args, errors.New("this wrapper requires desktop authentication. Remove service, Connect or session credentials and enable app integration")
		}
	}
	for _, a := range args {
		if a == "--" {
			break
		}
		key, _, _ := strings.Cut(a, "=")
		switch key {
		case "--session", "--secret-key", "--config", "--reason", "--debug":
			return why, args, errors.New("session, secret-key, config, debug and repeated reason options are not accepted")
		}
	}
	return why, args, nil
}
