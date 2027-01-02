<h1 align="center">
  <img src="docs/assets/header.svg" alt="op-reason" width="100%">
</h1>

<p align="center">
  <strong>Review 1Password CLI requests on Linux before they run.</strong>
</p>
<p align="center">
  <a href="#try-it">Try it</a> ·
  <a href="#install">Install</a> ·
  <a href="docs/usage.md">Usage</a> ·
  <a href="SECURITY.md">Security</a> ·
  <a href="CONTRIBUTING.md">Contribute</a>
</p>

With **op-reason**, a coding agent must explain why it needs access before running a 1Password CLI command. A desktop notification lets you keep typing in your current app. Select **Review request** to see the reason, project, caller and requested item together.

In this example, a deployment script accepts a token on standard input.

```sh
op --reason "Read the deploy token to restart the staging API" \
  read "op://Staging/Deployment/token" | ./deploy --token-stdin
```

<p align="center">
  <img src="docs/assets/approval.png" width="488" alt="Preview of a request from Codex to read the staging deploy token in example-api on main. The window offers Deny and Allow once.">
</p>

**Deny** stops the command. **Allow once** starts the CLI in a fresh terminal session. 1Password handles authentication and may show its own prompt. You can review the outcome later with `op-reason-log`.

Overlapping requests share a [review queue](docs/usage.md#review-overlapping-requests). Check the ones you want and choose **Allow selected** to deny the rest. **Allow all** and **Deny all** apply to the current list. Approved commands run one at a time.

<p align="center">
  <img src="docs/assets/queue.png" width="600" alt="Queue preview with two of four requests selected. Allow selected will approve those two and deny the others, including a newly arrived request.">
</p>

The original idea comes from **[pollenjp/op-reason](https://github.com/pollenjp/op-reason)**. See that project for Windows and WSL. This independent Linux implementation uses Go, GTK 4 and a private pseudoterminal for each request.

## Try it

You can preview the approval flow with sample data. The demo never runs the CLI or writes a request log.

You'll need a Linux desktop, [Go 1.25 or later](https://go.dev/doc/install), a C compiler, Make, pkg-config and GTK 4 development headers. On Debian or Ubuntu, install the build dependencies with `sudo apt install build-essential pkg-config libgtk-4-dev git`.

```sh
git clone https://github.com/swiftyspiffy/op-reason.git
cd op-reason
make build
./op-reason --demo
```

The default requires a desktop notification service that supports actions. The notification and review window share a 90-second timer. On GNOME the banner can appear over fullscreen apps and during Do Not Disturb. To silence the [approval sound](docs/usage.md#approval-sound), set `"approval_sound": false`.

To open the window immediately, try `./op-reason --demo dialog`. Set [`approval_mode`](docs/usage.md#settings) to `"dialog"` to keep that behavior.

Try `./op-reason --demo queue` to [review several fictional requests](docs/usage.md#try-the-queue-preview) in one window.

## Install

For real requests, install [1Password CLI](https://www.1password.dev/cli/get-started) at `/usr/bin/op` and [enable desktop app integration](https://www.1password.dev/cli/app-integration). Use a graphical session with a working Polkit authentication agent.

> [!IMPORTANT]
> Installation puts an `op` wrapper in `~/.local/bin`. Scripts that find it on PATH will need a reason and someone at the desktop to approve each request. To try a single call before installing, use `./op-reason` in place of `op`.

```sh
make install
hash -r
command -v op
```

Check that the path ends in `/.local/bin/op`. Then try a read-only request that discards the vault list.

```sh
op --reason "Check which vaults are available" vault list >/dev/null
op-reason-log
```

To remove the wrapper, run `make uninstall` from the checkout and then `hash -r`. The packaged CLI, settings and local history stay in place.

## How approvals work

- **A fresh terminal for each command.** Linux 1Password authorization [uses the terminal identity and start time](https://www.1password.dev/cli/app-integration-security). A new pseudoterminal separates successive calls without signing out your other terminals. A single command can still read multiple secrets.
- **A decision per request.** A queue decision covers only the requests listed at that moment. Caller detection recognizes Codex, Claude Code and T3 Code on a best-effort basis. A program with direct access to the original CLI can skip this wrapper.
- **A local record.** Reasons and recognized target names are stored in plaintext. Keep secrets out of reasons and arguments. A successful `op read` returns the value to its caller.

See the [usage guide](docs/usage.md) for agent instructions, timeouts, logs and troubleshooting, and the [security policy](SECURITY.md) for limitations and private reporting.

## License

[MIT](LICENSE) © 2026 swiftyspiffy. This project is independent of 1Password and is not endorsed or supported by 1Password.
