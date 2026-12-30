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
func ask(ctx context.Context, r request, timeout time.Duration, demo bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	project := r.Project
	if r.Branch != "" {
		project += "  ·  " + r.Branch
	}
	title := "1Password access"
	if demo {
		title += "   ·   Preview"
	}
	values := [...]string{
		title, fmt.Sprintf("%s  ·  PID %d", r.Agent, r.PID), r.Reason, r.Command, r.Target,
		r.FromVault, r.ToVault, r.Recipients, r.Options, project,
	}
	var s [len(values)]*C.char
	for i, v := range values {
		s[i] = C.CString(v)
		defer C.free(unsafe.Pointer(s[i]))
	}
	if C.dialog_open(s[0], s[1], s[2], s[3], s[4], s[5], s[6], s[7], s[8], s[9]) == 0 {
		return errors.New("no graphical approval window available. Request refused")
	}
	defer C.dialog_close()
	deadline := time.Now().Add(timeout)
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
