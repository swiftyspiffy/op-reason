# Contributing to op-reason

For a security concern, follow the [private reporting instructions](SECURITY.md#report-a-concern-privately). For a bug, include a small example using invented vault, item and project names. The [original project](https://github.com/pollenjp/op-reason) handles Windows and WSL. This repository targets native Linux desktops.

## Local development

Follow the [build instructions](README.md#try-it). You can build, test and preview changes without signing in to 1Password or installing the wrapper on your PATH.

```sh
make build
./op-reason --demo
make test
```

`make test` runs Go vet and the race detector. Tests use temporary directories, local processes and real Linux pseudoterminals. For the installer and virtual desktop checks on Debian or Ubuntu, also run

```sh
sudo apt install xvfb xauth dbus-daemon
make smoke
```

Notification tests use a private D-Bus session so they never send requests to your desktop. The smoke test uses a temporary installation directory. It checks the default behavior without a notification service, the dialog preview, refusal without a reason, upgrade, removal, log retention and refusal to overwrite an unrelated executable.

### Continuous integration

The [CI workflow](.github/workflows/ci.yml) checks formatting, module files, tests and installation. GitHub runs it when the repository becomes public and on subsequent pushes to `main` and pull requests. In a private copy, use **Actions → CI → Run workflow** or run the checks locally.

## Where to make a change

| Area | Start here |
| --- | --- |
| CLI options and approval flow | [main.go](main.go) |
| Caller detection, Git context and command parsing | [request.go](request.go) |
| Approval details and safety checks | [approval.go](approval.go) |
| Desktop notification and review action | [notification.go](notification.go) |
| Approval timer and native window | [dialog.go](dialog.go) and [dialog.c](dialog.c) |
| Shared review and caller isolation | [queue.go](queue.go) and [queue_test.go](queue_test.go) |
| Queue widgets and GTK tests | [queue.c](queue.c) and [scripts/queue_test.c](scripts/queue_test.c) |
| Terminal isolation, streams and cancellation | [run.go](run.go) |
| Settings, locks and local history | [state.go](state.go) |
| Regression tests | [main_test.go](main_test.go), [approval_test.go](approval_test.go), [notification_test.go](notification_test.go) and [scripts/smoke.sh](scripts/smoke.sh) |

Keep changes focused. Add a regression test for behavior changes and update the affected docs. Keep sample data fictional. When changing argument handling, test both the visible summary and the JSON record for sensitive values. Format Go files with `gofmt` and run both test targets before submitting.

## Checking desktop integration

For changes to the terminal or authentication flow, a maintainer with desktop integration enabled can run this command twice in the same shell.

```sh
./op-reason --reason "Check Linux desktop authorization" vault list --format=json >/dev/null
```

Allow the local request both times. Approve the first 1Password prompt and cancel the next. Check the outcomes with `./op-reason --log`. The first should succeed and the second should stop. A separate test should deny the local request and confirm that no 1Password prompt appears. Keep these checks out of automated runs.
