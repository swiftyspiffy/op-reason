package main

/*
#cgo pkg-config: gtk4
#include <stdlib.h>
#include "dialog.h"
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
	"unsafe"
)

var errDenied = errors.New("request denied")

const maxEntries = C.QUEUE_LIMIT

// Previews share the rendering and decisions, never the real queue or runner.
func preview(ctx context.Context, cfg config, queue bool) error {
	ctx, cancel := context.WithTimeout(ctx, cfg.approvalTimeout())
	defer cancel()
	first := request{Agent: "Codex", PID: 4182, Project: "example-api", Branch: "main",
		Reason: "Read the deploy token to restart the staging API", Command: "op read", Target: "op://Staging/Deployment/token"}
	b := &reviewBatch{demo: true}
	if queue {
		first.Reason = "Restart the staging API"
	}
	b.entries = append(b.entries, &entry{item: forReview(first)})
	if queue {
		second := first
		second.Reason, second.Target = "Check the database migration", "op://Staging/Postgres/password"
		third := request{Agent: "Claude Code", PID: 7741, Project: "release-tools", Branch: "publish",
			Reason: "Identify the package publisher", Command: "op item get", Target: "Build / Registry"}
		third.add("Fields", "username")
		b.entries = append(b.entries, &entry{item: forReview(second)}, &entry{item: forReview(third)})
	}
	return ask(ctx, b, cfg)
}

func openSingle(item reviewItem, demo bool, activation *C.char) bool {
	title := "1Password access"
	if demo {
		title += "   ·   Preview"
	}
	heading, caller, why := C.CString(title), C.CString(item.Caller), C.CString(item.Reason)
	defer C.free(unsafe.Pointer(heading))
	defer C.free(unsafe.Pointer(caller))
	defer C.free(unsafe.Pointer(why))
	if C.dialog_open(heading, caller, why, activation) == 0 {
		return false
	}
	for i, row := range item.Rows {
		label, text := C.CString(row.Label), C.CString(row.Value)
		C.dialog_row(C.int(i), label, text)
		C.free(unsafe.Pointer(label))
		C.free(unsafe.Pointer(text))
	}
	return true
}

func addRow(item reviewItem, incoming bool) {
	source := item.Caller
	var extra []string
	// The first two rows are always Command and Target.
	for _, row := range item.Rows[2:] {
		if row.Value == "" {
			continue
		}
		if row.Label == "Project" {
			source += "   /   " + row.Value
		} else {
			extra = append(extra, row.Label+"  "+row.Value)
		}
	}
	var fields [5]*C.char
	for i, s := range []string{item.Reason, item.Rows[0].Value, item.Rows[1].Value, source, strings.Join(extra, "\n")} {
		fields[i] = C.CString(s)
		defer C.free(unsafe.Pointer(fields[i]))
	}
	C.queue_add(fields[0], fields[1], fields[2], fields[3], fields[4], C.int(boolInt(incoming)))
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func ask(ctx context.Context, b *reviewBatch, cfg config) error {
	// Let commands submitted together reach the same first banner.
	if !b.demo {
		timer := time.NewTimer(100 * time.Millisecond)
	collect:
		for {
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case c := <-b.changes:
				b.apply(c)
			case <-timer.C:
				break collect
			}
		}
	}
	deadline, _ := ctx.Deadline()
	var activation *C.char
	if cfg.ApprovalMode == modeNotification {
		token, err := waitForReview(ctx, b, cfg.ApprovalSound)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return fmt.Errorf("%w. Set approval_mode to \"dialog\" in config.json to open the window directly", err)
		}
		activation = C.CString(token)
		defer C.free(unsafe.Pointer(activation))
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	b.drain()
	queued := len(b.entries) > 1
	unavailable := errors.New("no graphical approval window available. Request refused")
	if queued {
		if C.queue_open(activation, C.int(boolInt(b.demo))) == 0 {
			return unavailable
		}
	} else if !openSingle(b.entries[0].item, b.demo, activation) {
		return unavailable
	}
	defer C.dialog_close()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	added := 0
	presented := false
	// Replace the contents in place when another request joins an open
	// single review. Never present the window or play the sound twice.
	syncRows := func() {
		for added < len(b.entries) {
			addRow(b.entries[added].item, added > 0 && presented)
			added++
		}
		for i, e := range b.entries {
			if e.withdrawn {
				C.queue_withdraw(C.int(i))
			}
		}
	}
	if queued {
		syncRows()
	}
	C.dialog_present()
	presented = true
	if cfg.ApprovalMode == modeDialog && cfg.ApprovalSound {
		C.dialog_bell()
	}

	var sample <-chan time.Time
	if b.demo && queued {
		sample = time.After(6 * time.Second)
	}
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return context.DeadlineExceeded
		}
		result := C.dialog_poll(C.int((remaining + time.Second - 1) / time.Second))
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Now().After(deadline) {
			return context.DeadlineExceeded
		}
		switch result {
		case 1:
			for i, e := range b.entries {
				e.allowed = !queued || C.queue_allowed(C.int(i)) != 0
			}
			return nil
		case -1:
			return errDenied
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
			continue
		case c := <-b.changes:
			b.apply(c)
			b.drain()
		case <-sample:
			item := forReview(request{Agent: "Claude Code", PID: 7741, Project: "release-tools", Branch: "publish",
				Reason: "Send the build report to the team", Command: "op read", Target: "op://Build/Notifications/webhook"})
			b.entries = append(b.entries, &entry{item: item})
		}
		if !queued {
			if C.queue_open(nil, 0) == 0 {
				return unavailable
			}
			queued = true
		}
		syncRows()
	}
}
