# op-reason

A native Linux approval window for the 1Password CLI. Inspired by [pollenjp/op-reason](https://github.com/pollenjp/op-reason). Independent of 1Password.

```sh
op --reason "Check available vaults" vault list
op --reason "Check the staging deployment" read "op://Staging/Deployment/token" | ./deploy --token-stdin
op-reason --log
```

Put `--reason` first. Explain the task and the credential you need. Supply the usual 1Password arguments after it. `--reason="…"` also works. The wrapper removes that option before starting the CLI. `op --version`, `op --help` and standard subcommand help work without approval.

## Install

Requires Linux, Go 1.25 or newer, a C compiler, GTK 4 development headers, and 1Password CLI at `/usr/bin/op`. Enable [1Password desktop app integration](https://www.1password.dev/cli/app-integration) and use a graphical login with a working authentication agent. On Zorin or Ubuntu the build packages include `build-essential pkg-config libgtk-4-dev`.

```sh
make test
make build
./op-reason --demo
make install
hash -r
command -v op
```

The installer puts the binary in `~/.local/bin` and creates relative symlinks named `op` and `op-reason-log`. Put that directory ahead of `/usr/bin` in PATH. Programs using absolute paths or a different PATH remain unchanged. Existing scripts using the wrapper need reasons and a desktop user to approve their calls.

Run `make uninstall` and clear the shell command cache to revert. The installer leaves the packaged CLI, configuration and history alone.

## What happens

1. The wrapper checks the reason, identifies known callers from the process tree and looks up the current Git project. It serializes requests per state directory.
2. A GTK window shows the reason, caller, project, command summary and recognized target. **Deny**, Escape, closing the window, or a timeout stops the request before the CLI starts. A missing display or an unavailable audit log also stops the request.
3. **Allow once** launches one invocation of `/usr/bin/op` in a new session with a private controlling pseudoterminal. Confirm any required authentication in 1Password. The wrapper never asks for a password. [Linux desktop authorization](https://www.1password.dev/cli/app-integration-security) uses the terminal identity and start time. This process never calls `signout --all` for cleanup.
4. Standard output and diagnostics stay separate. The wrapper preserves the CLI exit code and releases the terminal and lock when it finishes. A local approval and a successful CLI call are separate events.

Use `op-reason --demo` for a preview with sample data. It makes no vault requests and writes no audit records.

## History and configuration

`op-reason-log` shows the last 20 finished requests. `op-reason --log --json` prints retained events as JSON Lines. Match events by `id`. Events include the time, caller, PID, project, branch, reason, command summary, recognized target, status and final exit code. History rotates at 1 MiB with one backup under `${XDG_STATE_HOME:-~/.local/state}/op-reason/` (directory 0700, files 0600).

Keep secrets out of reasons, identifiers and arguments. The reason and recognized vault, item and field names are **local plaintext metadata**. The log excludes raw argument lists, environment variables, stdin, stdout and stderr. Prefer a pipe to an application that accepts credentials through stdin. A successful `op read` still returns the actual value to its caller.

Optional settings in `${XDG_CONFIG_HOME:-~/.config}/op-reason/config.json` default to

```json
{
  "approval_timeout_seconds": 90,
  "queue_timeout_seconds": 120,
  "command_timeout_seconds": 300
}
```

Approval and queue limits are 1–3600 seconds. The command limit is 1–86400 seconds and includes 1Password authentication. Adjust it for long-running commands. Wrapper exit codes include 1 for denial or setup failure, 2 for invalid usage, 75 for a busy queue, 124 for a timeout and 130 for interruption.

## Scope

- This is a cooperative wrapper. Programs running as you can call the original CLI directly. Caller identification is best effort. A reason describes intent and does not limit what a program does with a returned credential.
- One approval covers one CLI process. Commands like `run`, `inject` and bulk item operations may access multiple secrets. The window summarizes known arguments. It does not inspect templates, child scripts or environment values.
- The wrapper is for desktop authorization. It refuses service accounts, Connect and explicit session credentials. Use noninteractive CLI arguments. File and pipe input pass through, but the private terminal does not forward keystrokes.
- The queue stays locked until the command exits. Avoid invoking the wrapper recursively under `op run` or chaining two wrappers in a shell pipe. Pipe to a consumer outside the wrapper instead.
- No background service, remote approval, SSH relay or shared approval cache is installed.

## Verification

`make test` runs vet and the Go tests with the race detector. Tests use local processes and temporary directories without accessing 1Password. To check desktop isolation, run the following command twice from the same shell, allowing both wrapper requests. Accept the first 1Password prompt and cancel the second. Check for a successful call followed by a dismissal.

```sh
op --reason "Verify desktop authorization" vault list --format=json >/dev/null
```
