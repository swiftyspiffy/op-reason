#!/bin/sh
# Exercise the shipped commands without changing PATH, accessing a vault, or
# touching the caller's installed wrapper, logs or configuration.
set -eu
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
export XDG_STATE_HOME="$tmp/state" XDG_CONFIG_HOME="$tmp/config"
bin="$tmp/bin"

make install BINDIR="$bin"
test "$(readlink "$bin/op")" = op-reason
test "$(readlink "$bin/op-reason-log")" = op-reason
"$bin/op-reason" --version
"$bin/op-reason-log" | grep -F 'No completed requests yet.'

# Without a notification service, the default must stop before opening GTK.
status=0
DBUS_SESSION_BUS_ADDRESS="unix:path=$tmp/missing" DISPLAY= WAYLAND_DISPLAY= \
    "$bin/op-reason" --demo >"$tmp/notification.log" 2>&1 || status=$?
test "$status" = 1
grep -Fq 'notification service unavailable' "$tmp/notification.log"

# The dialog override works without a notification service. Let the preview
# expire on its own virtual display and check that it left no request records.
mkdir -p "$XDG_CONFIG_HOME/op-reason"
echo '{"approval_timeout_seconds":1}' > "$XDG_CONFIG_HOME/op-reason/config.json"
check_preview() {
    status=0
    GIO_USE_VFS=local GDK_BACKEND=x11 GSK_RENDERER=cairo GTK_A11Y=none G_DEBUG=fatal-criticals \
        timeout 15s xvfb-run -a dbus-run-session -- "$bin/op-reason" --demo "$@" dialog \
        >"$tmp/preview.log" 2>&1 || status=$?
    if [ "$status" != 0 ] || ! grep -Fq 'Preview timed out. No 1Password command was run.' "$tmp/preview.log"; then
        cat "$tmp/preview.log" >&2
        exit 1
    fi
}
check_preview
check_preview queue
cc -o "$tmp/queue-test" scripts/queue_demo_test.c dialog.c $(pkg-config --cflags --libs gtk4)
GIO_USE_VFS=local GDK_BACKEND=x11 GSK_RENDERER=cairo GTK_A11Y=none G_DEBUG=fatal-criticals \
    timeout 15s xvfb-run -a dbus-run-session -- "$tmp/queue-test"
test ! -e "$XDG_STATE_HOME/op-reason/log.jsonl"

# A bare request must stop before invoking the CLI, even without a display.
status=0
DISPLAY= WAYLAND_DISPLAY= "$bin/op" vault list >/dev/null 2>"$tmp/error.log" || status=$?
test "$status" = 2
grep -Fq -- '--reason' "$tmp/error.log"
"$bin/op-reason-log" --json | grep -Fq '"result":"refused"'

# A partial recipient list must fail before GTK or 1Password can start.
status=0
env -i PATH="$PATH" XDG_CONFIG_HOME="$XDG_CONFIG_HOME" XDG_STATE_HOME="$XDG_STATE_HOME" \
    "$bin/op" --reason "Test an incomplete share" item share Example --emails 'alice@example.com,' \
    >/dev/null 2>"$tmp/error.log" || status=$?
test "$status" = 2
grep -Fq -- '--emails' "$tmp/error.log"
grep -F '"command":"op item share"' "$XDG_STATE_HOME/op-reason/log.jsonl" | grep -Fq '"result":"refused"'
if grep -Fq 'alice@example.com' "$tmp/error.log" "$XDG_STATE_HOME/op-reason/log.jsonl"; then
    echo 'Refusal disclosed an address' >&2
    exit 1
fi

make install BINDIR="$bin"
make uninstall BINDIR="$bin"
test ! -e "$bin/op-reason"
test ! -L "$bin/op"
test ! -L "$bin/op-reason-log"
test -s "$XDG_STATE_HOME/op-reason/log.jsonl"

# Never replace a pre-existing third-party command.
echo unrelated > "$bin/op"
if make install BINDIR="$bin" >"$tmp/conflict.log" 2>&1; then
    echo 'Install unexpectedly succeeded despite a conflicting op command' >&2
    exit 1
fi
grep -Fq 'Refusing to replace' "$tmp/conflict.log"
test "$(cat "$bin/op")" = unrelated
echo 'Preview, refusal, installation, upgrade, removal and conflict checks passed.'
