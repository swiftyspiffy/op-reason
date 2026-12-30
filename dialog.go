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
	if C.dialog_open(heading, caller, why) == 0 {
		return errors.New("no graphical approval window available. Request refused")
	}
	defer C.dialog_close()
	for i, row := range r.rows() {
		label, text := C.CString(row.label), C.CString(row.value)
		C.dialog_row(C.int(i), label, text)
		C.free(unsafe.Pointer(label))
		C.free(unsafe.Pointer(text))
	}
	C.dialog_present()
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
