package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

const (
	modeDialog       = "dialog"
	modeNotification = "notification"
)

type config struct {
	ApprovalMode    string `json:"approval_mode"`
	ApprovalSound   bool   `json:"approval_sound"`
	ApprovalSeconds int    `json:"approval_timeout_seconds"`
	QueueSeconds    int    `json:"queue_timeout_seconds"`
	CommandSeconds  int    `json:"command_timeout_seconds"`
}

func (c config) validMode() bool {
	return c.ApprovalMode == modeDialog || c.ApprovalMode == modeNotification
}

func (c config) approvalTimeout() time.Duration {
	return time.Duration(c.ApprovalSeconds) * time.Second
}

func (c config) queueTimeout() time.Duration { return time.Duration(c.QueueSeconds) * time.Second }

func loadConfig() (config, error) {
	cfg := config{
		ApprovalMode:    modeNotification,
		ApprovalSound:   true,
		ApprovalSeconds: 90,
		QueueSeconds:    120,
		CommandSeconds:  300,
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return cfg, err
	}
	b, err := os.ReadFile(filepath.Join(dir, "op-reason", "config.json"))
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF || !cfg.validMode() ||
		cfg.ApprovalSeconds < 1 || cfg.ApprovalSeconds > 3600 ||
		cfg.QueueSeconds < 1 || cfg.QueueSeconds > 3600 ||
		cfg.CommandSeconds < 1 || cfg.CommandSeconds > 86400 {
		return cfg, errors.New("invalid op-reason config.json. Check approval_mode, approval_sound and timeout settings")
	}
	return cfg, nil
}

func stateDir() (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(base) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "state")
	}
	dir := filepath.Join(base, "op-reason")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() || fi.Mode().Perm()&0077 != 0 {
		return "", errors.New("op-reason needs a private state directory (mode 0700)")
	}
	return dir, nil
}

func checkPrivateFile(fi os.FileInfo) error {
	if !fi.Mode().IsRegular() || fi.Mode().Perm() != 0600 {
		return errors.New("op-reason requires a private regular file (mode 0600)")
	}
	return nil
}

func privateFile(path string, flags int) (*os.File, error) {
	f, err := os.OpenFile(path, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0600)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err == nil {
		err = checkPrivateFile(fi)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func takeLock(ctx context.Context, dir string, wait time.Duration) (*os.File, error) {
	f, err := privateFile(filepath.Join(dir, "request.lock"), os.O_CREATE|os.O_RDWR)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for ctx.Err() == nil {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) {
			f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
	f.Close()
	return nil, errors.New("another request is still waiting for approval or running")
}

type event struct {
	Time time.Time `json:"time"`
	request
	Result string `json:"result"`
	Exit   *int   `json:"exit,omitempty"`
}

const logName = "log.jsonl"

func record(dir string, r request, result string, code int) error {
	e := event{Time: time.Now(), request: r, Result: result}
	if code >= 0 {
		e.Exit = &code
	}
	// Refusals and queue timeouts can be recorded while another caller has the request lock.
	lock, err := privateFile(filepath.Join(dir, "log.lock"), os.O_CREATE|os.O_RDWR)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		// Wait briefly for a concurrent record, never indefinitely on a stale writer.
		for i := 0; i < 50 && errors.Is(err, unix.EWOULDBLOCK); i++ {
			time.Sleep(10 * time.Millisecond)
			err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		}
		if err != nil {
			return fmt.Errorf("audit log unavailable: %w", err)
		}
	}
	path := filepath.Join(dir, logName)
	if fi, err := os.Lstat(path); err == nil {
		if err := checkPrivateFile(fi); err != nil {
			return err
		}
		if fi.Size() >= 1<<20 {
			if err := os.Rename(path, filepath.Join(dir, "log.1.jsonl")); err != nil {
				return err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := privateFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := json.NewEncoder(f).Encode(e); err != nil {
		return err
	}
	return f.Sync()
}

func showLog(asJSON bool) error {
	dir, err := stateDir()
	if err != nil {
		return err
	}
	var events []event
	for _, name := range []string{"log.1.jsonl", logName} {
		f, err := privateFile(filepath.Join(dir, name), os.O_RDONLY)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		scan := bufio.NewScanner(f)
		for scan.Scan() {
			var e event
			if json.Unmarshal(scan.Bytes(), &e) != nil {
				continue
			}
			if asJSON {
				if err := json.NewEncoder(os.Stdout).Encode(e); err != nil {
					f.Close()
					return err
				}
			} else if e.Exit != nil {
				events = append(events, e)
			}
		}
		f.Close()
		if err := scan.Err(); err != nil {
			return err
		}
	}
	if asJSON {
		return nil
	}
	if len(events) == 0 {
		fmt.Println("No completed requests yet.")
		return nil
	}
	for _, e := range events[max(0, len(events)-20):] {
		fmt.Printf("%s  %-12s  %s  ·  %s  ·  %s %s\n", e.Time.Local().Format("Jan 02 15:04:05"), safe(e.Result), safe(e.Agent), safe(e.Project), safe(e.Command), safe(e.Target))
		if e.Reason != "" {
			fmt.Printf("  %s\n", safe(e.Reason))
		}
	}
	return nil
}
