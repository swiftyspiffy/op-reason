package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

var errDismissed = errors.New("1Password authorization dismissed")

// Forward diagnostics separately. Nothing from either stream goes into the log.
type diagnostics struct {
	dest      io.Writer
	tail      string
	dismissed bool
}

func (d *diagnostics) Write(b []byte) (int, error) {
	const marker = "authorization prompt dismissed"
	s := d.tail + strings.ToLower(string(b))
	d.dismissed = d.dismissed || strings.Contains(s, marker)
	d.tail = s[max(0, len(s)-len(marker)):]
	return d.dest.Write(b)
}

func execute(ctx context.Context, args []string) (int, error) {
	cmd := exec.CommandContext(ctx, opPath, args...)
	cmd.Env = append(cmd.Environ(), "OP_BIOMETRIC_UNLOCK_ENABLED=true", "OP_DEBUG=false")
	return isolated(ctx, cmd, os.Stdin, os.Stdout, os.Stderr)
}

// The controlling terminal defines the desktop approval's lifetime. Keep the
// master open through Wait, and never route binary output through a terminal.
func isolated(ctx context.Context, cmd *exec.Cmd, in *os.File, out, errOut io.Writer) (int, error) {
	master, slave, err := pty.Open()
	if err != nil {
		return 1, err
	}
	defer master.Close()

	// Linux ties Pdeathsig to the creating thread, not just the Go process.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	attr := &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0, Pdeathsig: syscall.SIGKILL}
	cmd.SysProcAttr = attr
	cmd.Stdin = slave
	if in != nil {
		if _, err := unix.IoctlGetTermios(int(in.Fd()), unix.TCGETS); err != nil {
			// Preserve pipe/file input, including /dev/null, byte for byte. The
			// child still has a fresh controlling terminal on descriptor 3.
			cmd.Stdin = in
			cmd.ExtraFiles = []*os.File{slave}
			attr.Ctty = 3
		}
	}
	diag := &diagnostics{dest: errOut}
	cmd.Stdout, cmd.Stderr = out, diag
	cmd.Cancel = func() error {
		// Include any process started by "op run" in the same process group.
		err := unix.Kill(-cmd.Process.Pid, unix.SIGKILL)
		if errors.Is(err, unix.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = 2 * time.Second
	err = cmd.Start()
	slave.Close()
	if err != nil {
		return 1, err
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return 1, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code := exit.ExitCode()
		if code < 0 {
			code = 128 + int(exit.Sys().(syscall.WaitStatus).Signal())
		}
		if diag.dismissed {
			return code, errDismissed
		}
		return code, nil
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}
