package main

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// A private bus keeps test messages off the user's desktop.
func notificationBus(t *testing.T) *dbus.Conn {
	t.Helper()
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Skip("requires dbus-daemon")
	}
	daemon := exec.CommandContext(t.Context(), "dbus-daemon", "--session", "--nofork", "--print-address=1")
	out, err := daemon.StdoutPipe()
	must(t, err)
	must(t, daemon.Start())
	t.Cleanup(func() { daemon.Wait() })
	address, err := bufio.NewReader(out).ReadString('\n')
	must(t, err)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(address))
	bus, err := dbus.ConnectSessionBus()
	must(t, err)
	t.Cleanup(func() { bus.Close() })
	_, err = bus.RequestName(notifications, dbus.NameFlagDoNotQueue)
	must(t, err)
	return bus
}

func TestNotification(t *testing.T) {
	for _, tc := range []struct {
		name, action string
		sound        bool
	}{
		{"review", "review", true},
		{"default", "default", true},
		{"silent", "review", false},
		{"dismiss", "dismiss", true},
		{"timeout", "timeout", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bus := notificationBus(t)
			action := tc.action
			const id = uint32(23)
			timeout := 3 * time.Second
			waitForExpiry := action == "dismiss" || action == "timeout"
			if waitForExpiry {
				timeout = 300 * time.Millisecond
			}
			closed := make(chan uint32, 1)
			must(t, bus.ExportMethodTable(map[string]any{
				"GetCapabilities": func() ([]string, *dbus.Error) { return []string{"actions"}, nil },
				"Notify": func(app string, replaces uint32, icon, title, body string, actions []string, hints map[string]dbus.Variant, expiryMS int32) (uint32, *dbus.Error) {
					if app != "op-reason" || icon != "dialog-password" || hints["image-path"].Value() != "1password" {
						t.Error("expected the 1Password image with op-reason as the sender")
					}
					if !strings.Contains(title, "Preview") || !strings.Contains(body, "Codex") ||
						!slices.Equal(actions, []string{"default", "Review request", "review", "Review request"}) {
						t.Error("unexpected notification content or actions")
					}
					if hints["urgency"].Value() != byte(2) || expiryMS <= 0 || int64(expiryMS) > timeout.Milliseconds() {
						t.Errorf("expected a persistent banner bounded by the approval timeout, got %v and %d ms", hints, expiryMS)
					}
					sound, mute := hints["sound-name"].Value(), hints["suppress-sound"].Value()
					if tc.sound && (sound != "message-new-instant" || mute != nil) {
						t.Error("expected the desktop message sound")
					}
					if !tc.sound && (mute != true || sound != nil) {
						t.Error("expected a silent notification")
					}
					// Send signals before the Notify reply, as a fast desktop might.
					bus.Emit(notificationPath, notifications+".ActionInvoked", id+1, "review")
					bus.Emit(notificationPath, notifications+".ActionInvoked", id, "allow")
					if action == "dismiss" {
						bus.Emit(notificationPath, notifications+".NotificationClosed", id, uint32(2))
						bus.Emit(notificationPath, notifications+".ActionInvoked", id, "review")
					} else if action != "timeout" {
						bus.Emit(notificationPath, notifications+".ActivationToken", id, "sample")
						bus.Emit(notificationPath, notifications+".ActionInvoked", id, action)
					}
					return id, nil
				},
				"CloseNotification": func(got uint32) *dbus.Error { closed <- got; return nil },
			}, notificationPath, notifications))

			ctx, cancel := context.WithTimeout(t.Context(), timeout)
			defer cancel()
			token, err := waitForReview(ctx, &reviewBatch{demo: true, entries: []*entry{{item: reviewItem{Agent: "Codex"}}}}, tc.sound)
			if waitForExpiry {
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("request should remain pending until expiry, got %v", err)
				}
			} else if err != nil || token != "sample" {
				t.Fatalf("review activation = %q, %v", token, err)
			}
			if action == "dismiss" {
				return // The notification service already retired this ID.
			}
			select {
			case got := <-closed:
				if got != id {
					t.Errorf("closed notification %d", got)
				}
			case <-time.After(time.Second):
				t.Error("notification was not withdrawn")
			}
		})
	}
}

func TestNotificationUnavailable(t *testing.T) {
	for _, problem := range []string{"missing bus", "no actions"} {
		t.Run(problem, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			cfg, err := loadConfig()
			must(t, err)
			if problem == "missing bus" {
				t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+t.TempDir()+"/missing")
			} else {
				bus := notificationBus(t)
				must(t, bus.ExportMethodTable(map[string]any{
					"GetCapabilities": func() ([]string, *dbus.Error) { return []string{"body"}, nil },
				}, notificationPath, notifications))
			}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			code, err := handle(ctx, t.TempDir(), cfg, request{}, nil, ask, nil)
			if code != 1 || err == nil || !strings.Contains(err.Error(), "notification") {
				t.Fatalf("expected notification failure before opening a dialog or running op, got %d, %v", code, err)
			}
		})
	}
}

func TestQueuePreview(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	bus := notificationBus(t)
	const id = uint32(91)
	closed := make(chan uint32, 1)
	must(t, bus.ExportMethodTable(map[string]any{
		"GetCapabilities": func() ([]string, *dbus.Error) { return []string{"actions"}, nil },
		"Notify": func(_ string, _ uint32, _ string, title, body string, actions []string, hints map[string]dbus.Variant, _ int32) (uint32, *dbus.Error) {
			if !strings.Contains(title, "Preview") || body != "3 requests awaiting approval" ||
				!slices.Equal(actions, []string{"default", "Review requests", "review", "Review requests"}) ||
				hints["urgency"].Value() != byte(2) || hints["sound-name"].Value() != "message-new-instant" {
				t.Errorf("unexpected queue notification: %q, %q, %v", title, body, actions)
			}
			// Leave it unopened and let the test context expire.
			return id, nil
		},
		"CloseNotification": func(got uint32) *dbus.Error { closed <- got; return nil },
	}, notificationPath, notifications))
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	code, err := cli(ctx, "op-reason", []string{"--demo", "queue"})
	if code != 0 || err != nil {
		t.Fatalf("preview returned %d, %v", code, err)
	}
	select {
	case got := <-closed:
		if got != id {
			t.Fatalf("closed notification %d", got)
		}
	case <-time.After(time.Second):
		t.Fatal("preview banner was not withdrawn")
	}
	if files, err := os.ReadDir(state); err != nil || len(files) != 0 {
		t.Fatalf("preview touched request state: %v, %v", files, err)
	}
}

func TestNotificationUpdatesInPlace(t *testing.T) {
	bus := notificationBus(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	b := &reviewBatch{entries: []*entry{{item: forReview(testRequest("one"))}}, changes: make(chan change, 1)}
	const id = uint32(43)
	must(t, bus.ExportMethodTable(map[string]any{
		"GetCapabilities": func() ([]string, *dbus.Error) { return []string{"actions"}, nil },
		"Notify": func(_ string, replaces uint32, _ string, title, body string, actions []string, hints map[string]dbus.Variant, _ int32) (uint32, *dbus.Error) {
			if title != "1Password access requested" {
				t.Error("unexpected title")
			}
			if replaces == 0 {
				if body != "Example is waiting for your review." || hints["sound-name"].Value() != "message-new-instant" {
					t.Error("expected one initial sound and caller label")
				}
				b.changes <- change{entry: &entry{item: forReview(testRequest("two"))}}
			} else {
				if replaces != id || body != "2 requests awaiting approval" || actions[1] != "Review requests" || hints["suppress-sound"].Value() != true || hints["sound-name"].Value() != nil {
					t.Error("expected silent count update")
				}
				bus.Emit(notificationPath, notifications+".ActionInvoked", id, "review")
			}
			return id, nil
		},
	}, notificationPath, notifications))
	_, err := waitForReview(ctx, b, true)
	must(t, err)
	if len(b.entries) != 2 {
		t.Fatal("lost the new request")
	}
}
