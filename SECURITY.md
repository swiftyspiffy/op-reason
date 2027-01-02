# Security policy

## Report a concern privately

Email [the maintainer](mailto:swiftyspiffy@gmail.com) with the subject **op-reason security report**. Include the version or commit, Linux distribution, expected behavior and a minimal reproduction using invented data. Please keep security reports out of public issues and pull requests until a fix is available.

Never send a vault export, real secret reference, token, account details, raw log or screenshot of a real approval. Use `op-reason --demo` for a safe example.

## What the wrapper protects

Use op-reason to review requests from a cooperative tool or person on your Linux desktop. It requires a reason and a local decision before launching an operational command. Missing approval, an unavailable display or failure to record the request prevents the CLI from starting. Basic help and version checks are exempt.

By default, op-reason sends the caller label or pending count to the desktop notification service. The service can display it on the lock screen or retain it in notification history. The notification omits the reason, command, target and project. Its only action opens the review window.

Overlapping requests share a review window. Each wrapper exchanges only the review summary and the corresponding decision over a temporary Linux abstract Unix socket. Both ends check the peer’s user ID and executable. Arguments, environment and command streams stay with the original caller. A missing or mismatched decision cannot authorize a request.

**Allow once** starts one CLI invocation. In the queue, **Allow selected** denies unchecked requests and **Allow all** applies only to the current list. Each approved request runs separately. The wrapper creates a fresh controlling pseudoterminal and closes it after the command exits. This uses [1Password's Linux session model](https://www.1password.dev/cli/app-integration-security). The wrapper never collects your account password. Only approve a 1Password prompt you expected.

### Limits

- Software running as your user can call the packaged CLI directly, change the wrapper or modify its local records. A process name, project and reason help you review a request. They cannot prove who initiated it.
- Check the operation as well as the reason. Summaries can hide arguments and omit targets. The wrapper does not inspect templates, child scripts, piped content or environment values for secret references.
- One command can return an entire item or multiple secrets. The caller receives the actual CLI output. Approval cannot control what the caller does next or revoke data already returned. Use the narrowest field or credential that meets the need.
- Desktop approval is interactive. The wrapper rejects explicit sessions, service account tokens and Connect credentials. It cannot provide unattended authorization or isolate an untrusted agent.

## Local data

The per-user state directory defaults to `~/.local/state/op-reason`. Its mode is `0700`, with files created as `0600`. The [usage guide](docs/usage.md#read-the-history) covers rotation and event types.

| Stored in plaintext | Excluded from request records |
| --- | --- |
| Reason, command summary, recognized vault, item or reference names | Raw argument list, field values returned by the CLI, stdin, stdout and stderr |
| Caller label and PID, project name, Git branch | Full process tree, complete working directory and environment |
| Request ID, time, result and exit code | Desktop authentication input |

The log keeps the full action for access changes, including grant or revoke. [Approval details](docs/usage.md#review-who-gets-access) such as move destinations, recipients, permission lists, service account names and scopes, field selectors, export paths and file modes are shared with the local reviewer and omitted from the log. A vault or field that appears in a logged target, reference or reason is still recorded.

Names and reasons can themselves reveal sensitive information. Use generic identifiers and never put secret values in them. Keep shell tracing off. Review any diagnostic material before sharing it. Uninstalling leaves your local history in place.
