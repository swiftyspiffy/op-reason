package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	notifications    = "org.freedesktop.Notifications"
	notificationPath = "/org/freedesktop/Notifications"
)

type reviewNotice struct {
	title, body, action string
}

// Send only the caller label or count to the desktop.
func (b *reviewBatch) notice() reviewNotice {
	title := "1Password access requested"
	if b.demo {
		title = "1Password access · Preview"
	}
	pending := 0
	for _, e := range b.entries {
		if !e.withdrawn {
			pending++
		}
	}
	if pending > 1 {
		return reviewNotice{title, fmt.Sprintf("%d requests awaiting approval", pending), "Review requests"}
	}
	return reviewNotice{title, b.entries[0].item.Agent + " is waiting for your review.", "Review request"}
}

// A notification can open the review window but cannot grant or deny access.
func waitForReview(ctx context.Context, b *reviewBatch, sound bool) (string, error) {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return "", errors.New("desktop notification service unavailable")
	}
	defer bus.Close()

	service := bus.Object(notifications, notificationPath)
	var capabilities []string
	if err := service.CallWithContext(ctx, notifications+".GetCapabilities", 0).Store(&capabilities); err != nil ||
		!slices.Contains(capabilities, "actions") {
		return "", errors.New("desktop notifications with actions are required for notification mode")
	}

	// Pin the service for this request. Notification IDs are local to a server.
	var sender string
	if err := bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, notifications).Store(&sender); err != nil {
		return "", errors.New("desktop notification service unavailable")
	}
	service = bus.Object(sender, notificationPath)
	signals := make(chan *dbus.Signal, 8)
	bus.Signal(signals)
	if err := bus.AddMatchSignalContext(ctx, dbus.WithMatchSender(sender),
		dbus.WithMatchObjectPath(notificationPath), dbus.WithMatchInterface(notifications)); err != nil {
		return "", errors.New("could not listen for notification actions")
	}

	var id uint32
	notify := func() error {
		notice := b.notice()
		actions := []string{"default", notice.action, "review", notice.action}
		// GNOME ignores the supplied timeout for banners. Critical urgency keeps
		// the banner visible until we withdraw it or the user dismisses it.
		hints := map[string]dbus.Variant{
			"urgency":    dbus.MakeVariant(byte(2)),
			"image-path": dbus.MakeVariant("1password"),
		}
		if sound && id == 0 {
			hints["sound-name"] = dbus.MakeVariant("message-new-instant")
		} else {
			hints["suppress-sound"] = dbus.MakeVariant(true)
		}
		deadline, _ := ctx.Deadline()

		err := service.CallWithContext(ctx, notifications+".Notify", 0,
			"op-reason", id, "dialog-password", notice.title, notice.body,
			actions, hints, int32(max(1, time.Until(deadline).Milliseconds()))).Store(&id)
		if err != nil || id == 0 {
			return errors.New("could not show the review notification")
		}
		return nil
	}
	b.drain()
	if err := notify(); err != nil {
		return "", err
	}
	defer func() {
		if id != 0 {
			service.Call(notifications+".CloseNotification", dbus.FlagNoReplyExpected, id)
		}
	}()

	var token string
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case c := <-b.changes:
			before := b.notice()
			b.apply(c)
			b.drain()
			if b.notice() != before {
				if err := notify(); err != nil {
					return "", err
				}
			}
		case signal, ok := <-signals:
			if !ok {
				return "", errors.New("desktop notification connection lost")
			}
			if signal.Sender != sender || signal.Path != notificationPath || len(signal.Body) != 2 || signal.Body[0] != id {
				continue
			}
			value, _ := signal.Body[1].(string)
			switch signal.Name {
			case notifications + ".ActivationToken":
				token = value
			case notifications + ".ActionInvoked":
				if value == "default" || value == "review" {
					return token, nil
				}
			case notifications + ".NotificationClosed":
				// Dismissal retires the ID without making an approval decision.
				id = 0
				// Later callers need their own visible review.
				b.stopJoining()
				<-ctx.Done()
				return "", ctx.Err()
			}
		}
	}
}
