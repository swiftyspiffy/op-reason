package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var testQueueConfig = config{ApprovalSeconds: 5, QueueSeconds: 3, CommandSeconds: 3}

func testRequest(id string) request {
	r := request{ID: id, Reason: "Check " + id, Agent: "Example", PID: 42, Project: "example-api", Branch: "main",
		Command: "op item get", Target: "Registry", Options: "--format json"}
	r.add("Fields", "review-only-"+id)
	r.add("Warning", "Example warning")
	return r
}

// This process uses the production approval transport and lock, but does
// not link an approval to any real 1Password command or desktop interaction.
func TestQueueCaller(t *testing.T) {
	dir, id := os.Getenv("TEST_QUEUE_DIR"), os.Getenv("TEST_QUEUE_ID")
	if dir == "" || id == "" {
		t.Skip("subprocess only")
	}
	noPrompt := func(context.Context, *reviewBatch, config) error { return errors.New("unexpected second reviewer") }
	run := func(_ context.Context, args []string) (int, error) {
		if !slices.Equal(args, []string{"private-" + id}) {
			t.Fatal("wrong arguments")
		}
		marker := filepath.Join(dir, "running")
		f, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		must(t, err)
		f.Close()
		time.Sleep(120 * time.Millisecond)
		must(t, os.Remove(marker))
		fmt.Println("output-" + id)
		return 0, nil
	}
	code, err := handle(t.Context(), dir, testQueueConfig, testRequest(id), []string{"private-" + id}, noPrompt, run)
	if id == "unchecked" {
		if code != 1 || !errors.Is(err, errDenied) {
			t.Fatalf("unchecked request: %d %v", code, err)
		}
	} else if code != 0 || err != nil {
		t.Fatalf("approved request: %d %v", code, err)
	}
}

func TestQueuedProcesses(t *testing.T) {
	dir := t.TempDir()
	ids := []string{"one", "unchecked", "two"}
	var commands []*exec.Cmd
	var output [3]bytes.Buffer
	review := func(ctx context.Context, b *reviewBatch, _ config) error {
		for i, id := range ids {
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestQueueCaller$")
			cmd.Env = append(os.Environ(), "TEST_QUEUE_DIR="+dir, "TEST_QUEUE_ID="+id)
			cmd.Stdout, cmd.Stderr = &output[i], &output[i]
			if err := cmd.Start(); err != nil {
				return err
			}
			commands = append(commands, cmd)
		}
		for len(b.entries) < 4 {
			select {
			case c := <-b.changes:
				b.apply(c)
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		// The caller hosting the window is itself left unchecked.
		for _, e := range b.entries {
			if !slices.Equal(e.item.Rows, testRequest(e.item.ID).rows()) {
				t.Error("review details lost during transfer")
			}
			e.allowed = e.item.ID == "one" || e.item.ID == "two"
		}
		return nil
	}
	code, err := handle(t.Context(), dir, testQueueConfig, testRequest("host"), nil, review, nil)
	for i, cmd := range commands {
		if err := cmd.Wait(); err != nil {
			t.Errorf("%s: %v %s", ids[i], err, output[i].String())
		}
		for _, id := range ids {
			if strings.Contains(output[i].String(), "output-"+id) != (ids[i] == id && id != "unchecked") {
				t.Error("wrong caller received output")
			}
		}
	}
	if code != 1 || !errors.Is(err, errDenied) {
		t.Fatalf("host decision: %d %v", code, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, logName))
	must(t, err)
	for _, private := range []string{"private-", "review-only-", "Example warning", "--format", "output-"} {
		if bytes.Contains(data, []byte(private)) {
			t.Error("private data in audit log")
		}
	}
	for event, n := range map[string]int{"requested": 4, "denied": 2, "allowed": 2, "completed": 2} {
		if bytes.Count(data, []byte(`"result":"`+event+`"`)) != n {
			t.Errorf("wrong count for %s", event)
		}
	}
}

func TestSharedDecision(t *testing.T) {
	for _, tc := range []struct {
		name         string
		result, want error
	}{
		{"allow all", nil, nil}, {"deny all", errDenied, errDenied},
		{"timeout", context.DeadlineExceeded, context.DeadlineExceeded},
		{"prompt failure", errors.New("unavailable"), errReviewLost},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			result := make(chan error, 1)
			review := func(ctx context.Context, b *reviewBatch, cfg config) error {
				go func() { result <- reviewTogether(t.Context(), dir, cfg, testRequest("second"), nil) }()
				select {
				case c := <-b.changes:
					b.apply(c)
				case <-ctx.Done():
					return ctx.Err()
				}
				for _, e := range b.entries {
					e.allowed = true
				}
				return tc.result
			}
			err := reviewTogether(t.Context(), dir, testQueueConfig, testRequest("first"), review)
			if !errors.Is(err, tc.result) {
				t.Fatalf("host: %v", err)
			}
			if err := <-result; !errors.Is(err, tc.want) {
				t.Fatalf("client: %v", err)
			}
		})
	}
}

func TestCallerWithdrawal(t *testing.T) {
	dir := t.TempDir()
	review := func(ctx context.Context, b *reviewBatch, cfg config) error {
		child, cancel := context.WithCancel(ctx)
		defer cancel()
		result := make(chan error, 1)
		go func() { result <- reviewTogether(child, dir, cfg, testRequest("second"), nil) }()
		for i := 0; i < 2; i++ {
			select {
			case c := <-b.changes:
				b.apply(c)
			case <-ctx.Done():
				return ctx.Err()
			}
			cancel()
		}
		if len(b.entries) != 2 || !b.entries[1].withdrawn || b.entries[0].withdrawn {
			t.Error("withdrawal changed the wrong request")
		}
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Errorf("canceled client: %v", err)
		}
		b.entries[0].allowed = true
		return nil
	}
	must(t, reviewTogether(t.Context(), dir, testQueueConfig, testRequest("first"), review))
}

func TestMissingOrMismatchedDecision(t *testing.T) {
	for _, reply := range []string{"", "other allowed", "client unknown"} {
		addr, err := reviewAddress(t.TempDir(), testQueueConfig)
		must(t, err)
		ln, err := net.ListenUnix(addr.Net, addr)
		must(t, err)
		go func() {
			defer ln.Close()
			conn, err := ln.AcceptUnix()
			if err != nil {
				return
			}
			defer conn.Close()
			conn.Read(make([]byte, maxReviewBytes))
			if reply != "" {
				conn.Write([]byte(reply))
			}
		}()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		err = joinReview(ctx, addr, forReview(testRequest("client")))
		cancel()
		if !errors.Is(err, errReviewLost) {
			t.Fatalf("unexpected result: %v", err)
		}
	}
}

func TestUnreviewedArrivalCannotInheritApproval(t *testing.T) {
	dir := t.TempDir()
	cfg := testQueueConfig
	addr, err := reviewAddress(dir, cfg)
	must(t, err)
	var late net.Conn
	review := func(ctx context.Context, b *reviewBatch, _ config) error {
		// A new connection exists, but its row has not reached the window.
		late, err = (&net.Dialer{}).DialContext(ctx, addr.Net, addr.Name)
		if err != nil {
			return err
		}
		data, err := json.Marshal(forReview(testRequest("late")))
		if err != nil {
			return err
		}
		if _, err = late.Write(data); err != nil {
			return err
		}
		for _, e := range b.entries {
			e.allowed = true
		}
		return nil
	}
	must(t, reviewTogether(t.Context(), dir, cfg, testRequest("first"), review))
	defer late.Close()
	late.SetReadDeadline(time.Now().Add(time.Second))
	var reply [128]byte
	if n, err := late.Read(reply[:]); n != 0 || err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("unreviewed connection was not closed: %d %v", n, err)
	}
}

func TestSimultaneousRequests(t *testing.T) {
	const count = 8
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	dir := t.TempDir()
	start := make(chan struct{})
	results := make(chan error, count)
	review := func(ctx context.Context, b *reviewBatch, _ config) error {
		for len(b.entries) < count {
			select {
			case c := <-b.changes:
				b.apply(c)
			case <-ctx.Done():
				return fmt.Errorf("only %d requests joined", len(b.entries))
			}
		}
		for _, e := range b.entries {
			e.allowed = true
		}
		return nil
	}
	for i := range count {
		go func() {
			<-start
			results <- reviewTogether(ctx, dir, testQueueConfig, testRequest(fmt.Sprint(i)), review)
		}()
	}
	close(start)
	for range count {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
}
