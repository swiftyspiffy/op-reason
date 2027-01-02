# Using op-reason

[Overview and installation](../README.md) · [Security](../SECURITY.md)

## Make a request

Put `--reason` before the command. Describe what you need and why in one line of up to 500 printable characters. The wrapper removes the reason before it starts the CLI. Both `--reason "…"` and `--reason="…"` work.

```sh
op --reason "Check access before deploying to staging" vault list >/dev/null
```

Select **Review request** in the desktop notification to open the approval window. Check the command, project and target before approving. **Deny**, Escape, closing the window or letting the timer expire stops the request. **Allow once** starts the command. Confirm any separate authentication prompt in 1Password.

### Review who gets access

- For `item move` and `item mv`, check **To vault** and, if supplied, **From vault**. Moving an item can change who can read it.
- For `item share`, check **Recipients**. The window lists addresses from every `--emails` flag. Without that flag, **Anyone with the link** can view the copy. Check **Options** for any `--expires-in` or `--view-once` setting.

Use an item name or ID for these commands. Separate addresses with commas and no spaces.

For vault, group and Connect access changes, check the full action, including **grant** or **revoke**, and the person, group or server affected. A vault revocation without specific permissions shows **Revoke all access**. For a new service account, check each **Vault** row, the expiration and whether the account can create vaults. A vault with no explicit permissions defaults to `read_items`.

### Review fields and file exports

For `item get`, **Fields** shows the requested field names, `label=` selectors and `type=` selectors. Repeated and comma-separated selections appear together. The window never fetches field values.

When the CLI writes directly to a file with `--out-file` or `-o`, check **Output file** and **File mode**. The wrapper displays relative paths under the working directory, preserving symlinks and `..` components. It warns about group or other access and forced overwrites. The mode describes the request. The wrapper does not check the resulting file. Shell redirection and other programs' file writes are outside the wrapper's view.

The wrapper refuses incomplete or ambiguous details such as duplicate output paths, unrecognized field assignments, empty recipients or unsafe characters. The extra detail rows have a combined limit of 500 characters. Scroll through longer requests before approving.

### Pass a value to another program

This example assumes you have a program called `deploy` that reads a token from standard input. Replace the sample reference and consumer with your own. In Bash, `pipefail` lets the shell report an error from either command.

```bash
set -o pipefail
op --reason "Read the deploy token to restart the staging API" \
  read "op://Staging/Deployment/token" | ./deploy --token-stdin
```

Use a consumer that handles empty input safely. A shell starts both sides of a pipeline even if you later deny the request. Avoid printing values, passing them in command arguments or enabling shell tracing.

Redirected input works, but the private terminal does not forward interactive keystrokes.

### Review overlapping requests

Start independent reads together, each with its own `--reason`. Requests from the same installation, desktop session, state directory and approval mode automatically share one review. The banner updates its count silently. A request that arrives while the window is open appears unchecked. The first request sets the review deadline.

- **Allow selected** runs the checked requests and denies every unchecked request.
- **Allow all** covers all requests in the current list. Scroll through the list before using it. The button pauses for half a second whenever another request joins.
- **Deny all**, Escape or closing the window stops every pending request in that review.

The window closes immediately after your decision. Each caller receives its own result. Approved commands run one at a time with separate terminals, streams and history records. 1Password can still prompt for each command. Execution order is not guaranteed. Wait for each result before submitting dependent operations or writes. Piping one wrapped command into another or nesting one inside `op run` can cause a queue timeout.

A review can hold up to 64 requests. If the first caller exits before a decision, the review stops and no command runs. Other callers can withdraw individually. A request that misses the decision cannot inherit approval.

### Coding agents

The wrapper works with ordinary shell commands. No agent plugin is required. A project instruction can be as short as this.

> For 1Password CLI access, use `~/.local/bin/op --reason "…" <command>`. State which credential you need and what you will do with it. Keep values out of chat, logs and command arguments. Submit independent reads concurrently with a separate reason for each. Keep their output separate and check each exit status. Run writes and dependent steps sequentially. Wait for the owner to approve. If a request is denied or times out, stop and report it. Do not bypass the wrapper or retry without permission.

## Commands

| Command | Behavior |
| --- | --- |
| `op-reason --demo` | Preview the configured mode with fictional data. |
| `op-reason --demo notification` or `op-reason --demo dialog` | Try one mode without changing settings, writing a request record or accessing 1Password. |
| `op-reason --demo queue` | Preview three fictional requests in one window. Add `dialog` to skip the notification. |
| `op-reason --help` | Show wrapper usage. |
| `op-reason --version` | Print the wrapper version. |
| `op --version` or `op item get --help` | Ask the packaged CLI for its version or help without a prompt. |
| `op-reason-log` or `op-reason --log` | Show the last 20 requests with a final outcome. |
| `op-reason --log --json` | Print all retained events as JSON Lines. |

### Try the queue preview

Run `./op-reason --demo queue` and select **Review requests**. Check the requests you want to allow. **Allow selected** approves those requests and denies every unchecked request in one step. **Allow all** and **Deny all** apply to the whole list regardless of the checkboxes.

If you're still reviewing after six seconds, a fourth sample appears unchecked. **Allow all** briefly pauses as its count updates. The window closes as soon as you choose an action.

The preview uses the same controls as a live queue. It stays separate from real requests, never runs the CLI and never writes to the log.

### Read the history

Events with the same `id` belong to one request. A typical success records `requested`, `allowed`, then `completed`. An `allowed` event means you gave local permission. Authentication or the command itself can still fail.

| Result | What happened |
| --- | --- |
| `refused` | Missing reason, invalid arguments or incompatible authentication settings. |
| `queue-error` | An approved request could not acquire the execution lock. |
| `denied`, `expired`, `prompt-error` | The local approval step stopped the request. |
| `dismissed` | The CLI reported that its authorization prompt was dismissed. |
| `completed`, `failed` | The command succeeded or reported an error. |
| `timed-out`, `interrupted` | The command exceeded its deadline or the wrapper received a signal. |

With `jq` installed, list finished requests without displaying reasons or targets.

```sh
op-reason --log --json | jq -r 'select(.exit != null) | [.time, .agent, .command, .result] | @tsv'
```

History lives in `${XDG_STATE_HOME:-~/.local/state}/op-reason/log.jsonl`. The next append after the file reaches 1 MiB rotates it to `log.1.jsonl`, keeping one backup. If the active log is not a regular file with mode `0600`, the wrapper stops before writing or rotating it. See [what gets recorded](../SECURITY.md#local-data).

## Settings

The optional file `${XDG_CONFIG_HOME:-~/.config}/op-reason/config.json` accepts the following settings. Omitted fields keep these defaults.

```json
{
  "approval_mode": "notification",
  "approval_sound": true,
  "approval_timeout_seconds": 90,
  "queue_timeout_seconds": 120,
  "command_timeout_seconds": 300
}
```

### Approval modes

**Notification** is the default, including when upgrading with an existing timeout-only configuration. The banner identifies op-reason as the sender and shows the caller label or the number of pending requests. The reason, target and project stay in the review window. On GNOME, the banner uses critical urgency to stay visible and can appear over fullscreen apps and during Do Not Disturb. Other desktops may handle banner duration differently.

Click the banner or **Review request** to open the window. Neither button starts focused. For the first half second, the window ignores clicks on the buttons, Escape and close requests. After that, you can click a button, use Tab to select one or press Escape to deny.

**Dialog** opens the window immediately. A single request starts with **Deny** focused. To use the original behavior, set `"approval_mode": "dialog"`. This mode works without a desktop notification service.

The banner and review window use the 1Password icon from your desktop theme. If the icon is unavailable, the window shows a padlock.

### Approval sound

By default, op-reason requests one sound when a review starts. Notification mode uses the desktop's message sound. Dialog mode uses the system bell. Opening a notification or adding a request to an open queue does not play another sound.

Set `"approval_sound": false` to silence both modes. Desktop sound settings and notification service support determine whether you hear the cue. You can test it with `./op-reason --demo`.

### Timeouts

The approval timer starts with the first request. Opening a notification or adding requests uses the remaining time. Dismissing the banner leaves the request pending until timeout and never grants or denies access.

After approval, `queue_timeout_seconds` limits the wait for another command to finish. The approval and queue timers each accept 1–3,600 seconds. The command timer accepts 1–86,400 seconds and includes 1Password authentication. For `op run`, it also includes the lifetime of the child command.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| No wrapper appears | Run `command -v op`. Put `$HOME/.local/bin` before `/usr/bin` in PATH and refresh the shell with `hash -r` or open a new terminal. |
| No review notification | Check the notification center. If the notification service is missing or does not support actions, the request stops. Use [dialog mode](#approval-modes) on those desktops. |
| Missing reason | Put `--reason` first, before any CLI flags or subcommands. |
| No graphical window | Try `op-reason --demo dialog` from your local graphical session. Headless CI and unattended jobs cannot answer the prompt. |
| Desktop authentication required | Check desktop integration. A session token, service account or Connect environment is incompatible with this wrapper. |
| Private state error | The state directory must be owned privately with mode `0700` and regular log and lock files with mode `0600`. Check ownership before changing any permissions. |
| Busy queue | Check for nested calls or long-running commands holding the execution lock. |

Wrapper exit codes include `1` for denial or setup failure, `2` for invalid usage, `75` for a queue error, `124` for a timeout and `130` for interruption. When the CLI runs, its own exit code can overlap. Use the history to distinguish them.
