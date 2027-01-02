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
	"time"
	"unsafe"
)

var errDenied = errors.New("request denied")

// One dialog per invocation. No shell, markup, or user-supplied UI code.
func ask(ctx context.Context, r request, cfg config, demo bool) error {
	return showDialog(ctx, cfg, requestNotice(r.Agent, demo), func(activation *C.char) bool {
		title := "1Password access"
		if demo {
			title += "   ·   Preview"
		}
		heading := C.CString(title)
		caller := C.CString(fmt.Sprintf("%s  ·  PID %d", r.Agent, r.PID))
		why := C.CString(r.Reason)
		defer C.free(unsafe.Pointer(heading))
		defer C.free(unsafe.Pointer(caller))
		defer C.free(unsafe.Pointer(why))
		if C.dialog_open(heading, caller, why, activation) == 0 {
			return false
		}
		for i, row := range r.rows() {
			label, text := C.CString(row.label), C.CString(row.value)
			C.dialog_row(C.int(i), label, text)
			C.free(unsafe.Pointer(label))
			C.free(unsafe.Pointer(text))
		}
		return true
	})
}

// The queue is a self-contained preview. No real requests reach this window.
func previewQueue(ctx context.Context, cfg config) error {
	notice := reviewNotice{"1Password access · Preview", "3 requests awaiting approval", "Review requests"}
	return showDialog(ctx, cfg, notice, func(activation *C.char) bool {
		return C.queue_demo_open(activation) != 0
	})
}

func showDialog(ctx context.Context, cfg config, notice reviewNotice, open func(*C.char) bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var activation *C.char
	var deadline time.Time
	if cfg.ApprovalMode == modeNotification {
		// Waiting for Review and deciding in GTK share the same time budget.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.approvalTimeout())
		defer cancel()
		deadline, _ = ctx.Deadline()
		token, err := waitForReview(ctx, notice, cfg.ApprovalSound)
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
	if !open(activation) {
		return errors.New("no graphical approval window available. Request refused")
	}
	defer C.dialog_close()
	if deadline.IsZero() {
		deadline = time.Now().Add(cfg.approvalTimeout())
	}
	if time.Now().After(deadline) {
		return context.DeadlineExceeded
	}
	C.dialog_present()
	// A notification already requested its own sound when the banner appeared.
	if cfg.ApprovalMode == modeDialog && cfg.ApprovalSound {
		C.dialog_bell()
	}
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return context.DeadlineExceeded
		}
		result := C.dialog_poll(C.int((remaining + time.Second - 1) / time.Second))
		if time.Now().After(deadline) {
			return context.DeadlineExceeded
		}
		switch result {
		case 1:
			return nil
		case -1:
			return errDenied
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
