package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// Share the exact display rows, including review-only warnings. Neither the
// audit record (which omits details) nor the original argv is suitable here.
type reviewItem struct {
	ID, Agent, Caller, Reason string
	Rows                      []detail
}

func forReview(r request) reviewItem {
	return reviewItem{r.ID, r.Agent, fmt.Sprintf("%s  ·  PID %d", r.Agent, r.PID), r.Reason, r.rows()}
}

type entry struct {
	item               reviewItem
	conn               *net.UnixConn
	withdrawn, allowed bool
}

type change struct {
	entry    *entry
	withdraw bool
}

// Only the reviewer mutates the list. Never reuse an index, even after
// cancellation: a checkbox must stay bound to the same connection.
type reviewBatch struct {
	entries  []*entry
	changes  chan change
	listener *net.UnixListener
	demo     bool
}

func (b *reviewBatch) stopJoining() {
	if b.listener != nil {
		b.listener.Close()
		b.listener = nil
	}
}

func (b *reviewBatch) apply(c change) {
	if c.withdraw {
		c.entry.withdrawn = true
		return
	}
	if len(b.entries) >= maxEntries {
		c.entry.conn.Close()
		return
	}
	b.entries = append(b.entries, c.entry)
}

func (b *reviewBatch) drain() {
	for {
		select {
		case c := <-b.changes:
			b.apply(c)
		default:
			return
		}
	}
}

// Binding a Linux abstract socket elects one reviewer without a daemon or
// stale socket files. Scope it to this user, state directory and desktop.
func reviewAddress(dir string, cfg config) (*net.UnixAddr, error) {
	var st unix.Stat_t
	if err := unix.Stat(dir, &st); err != nil {
		return nil, err
	}
	h := fnv.New64a()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s", os.Getenv("DISPLAY"), os.Getenv("WAYLAND_DISPLAY"), os.Getenv("DBUS_SESSION_BUS_ADDRESS"), cfg.ApprovalMode)
	name := fmt.Sprintf("@op-reason.%d.%x.%x.%x", os.Geteuid(), st.Dev, st.Ino, h.Sum64())
	return &net.UnixAddr{Net: "unixpacket", Name: name}, nil
}

// Abstract sockets lack filesystem permissions. Verify both ends before
// sending display information or trusting a decision.
func sameWrapper(conn *net.UnixConn) bool {
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	var peer *unix.Ucred
	if raw.Control(func(fd uintptr) {
		peer, _ = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}) != nil || peer == nil || int(peer.Uid) != os.Geteuid() {
		return false
	}
	self, err := os.Stat("/proc/self/exe")
	if err != nil {
		return false
	}
	other, err := os.Stat(fmt.Sprintf("/proc/%d/exe", peer.Pid))
	return err == nil && os.SameFile(self, other)
}

const maxReviewBytes = 64 << 10

var errReviewLost = errors.New("could not complete the shared review. Request refused")

// Each client sends one packet, then waits on its own connection. A closed
// connection, stale ID or unknown reply can never authorize a command.
func joinReview(ctx context.Context, addr *net.UnixAddr, item reviewItem) error {
	conn, err := (&net.Dialer{}).DialContext(ctx, addr.Net, addr.Name)
	if err != nil {
		return errReviewLost
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if !sameWrapper(conn.(*net.UnixConn)) {
		return errReviewLost
	}
	data, err := json.Marshal(item)
	if err != nil || len(data) > maxReviewBytes {
		return errIncomplete
	}
	if _, err = conn.Write(data); err != nil {
		return errReviewLost
	}
	var reply [128]byte
	n, err := conn.Read(reply[:])
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return errReviewLost
	}
	switch string(reply[:n]) {
	case item.ID + " allowed":
		return nil
	case item.ID + " denied":
		return errDenied
	case item.ID + " expired":
		return context.DeadlineExceeded
	default:
		return errReviewLost
	}
}

func (b *reviewBatch) receive(ctx context.Context, conn *net.UnixConn) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if !sameWrapper(conn) {
		return
	}
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	data := make([]byte, maxReviewBytes+1)
	n, err := conn.Read(data)
	e := &entry{conn: conn}
	if err != nil || n > maxReviewBytes || json.Unmarshal(data[:n], &e.item) != nil ||
		e.item.ID == "" || len(e.item.Rows) < 4 {
		return
	}
	conn.SetReadDeadline(time.Time{})
	select {
	case b.changes <- change{entry: e}:
	case <-ctx.Done():
		return
	}
	// No more messages are expected. EOF means the caller went away.
	conn.Read(data[:1])
	select {
	case b.changes <- change{entry: e, withdraw: true}:
	case <-ctx.Done():
	}
}

func reviewTogether(ctx context.Context, dir string, cfg config, r request, review prompt) error {
	ctx, cancel := context.WithTimeout(ctx, cfg.approvalTimeout())
	defer cancel()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	addr, err := reviewAddress(dir, cfg)
	if err != nil {
		return err
	}
	item := forReview(r)
	ln, err := net.ListenUnix(addr.Net, addr)
	if errors.Is(err, unix.EADDRINUSE) {
		return joinReview(ctx, addr, item)
	}
	if err != nil {
		return fmt.Errorf("start shared review: %w", err)
	}
	first := &entry{item: item}
	b := &reviewBatch{entries: []*entry{first}, changes: make(chan change), listener: ln}
	// Keep connections open long enough to deliver an explicit expiry.
	serving, stop := context.WithCancel(context.Background())
	defer stop()
	go func() {
		for {
			conn, err := ln.AcceptUnix()
			if err != nil {
				return
			}
			go b.receive(serving, conn)
		}
	}()
	err = review(ctx, b, cfg)
	b.stopJoining()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	// The reviewer's snapshot is final. Never drain arrivals after a click.
	for _, e := range b.entries[1:] {
		if e.withdrawn {
			continue
		}
		answer := "failed"
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			answer = "expired"
		case errors.Is(err, errDenied):
			answer = "denied"
		case err == nil && e.allowed:
			answer = "allowed"
		case err == nil:
			answer = "denied"
		}
		e.conn.Write([]byte(e.item.ID + " " + answer))
	}
	if err == nil && !first.allowed {
		return errDenied
	}
	return err
}
