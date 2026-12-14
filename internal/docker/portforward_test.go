package docker

import (
	"context"
	"io"
	"log"
	"testing"
)

type fakeForwarder struct {
	forwarded []PortBinding
	cancelled []PortBinding
}

func (f *fakeForwarder) ForwardPort(_ context.Context, hostBind string, hostPort, guestPort int) error {
	f.forwarded = append(f.forwarded, PortBinding{HostBind: hostBind, HostPort: hostPort, GuestPort: guestPort, Proto: "tcp"})
	return nil
}

func (f *fakeForwarder) CancelPort(_ context.Context, hostBind string, hostPort, guestPort int) error {
	f.cancelled = append(f.cancelled, PortBinding{HostBind: hostBind, HostPort: hostPort, GuestPort: guestPort, Proto: "tcp"})
	return nil
}

func TestPortManagerLifecycle(t *testing.T) {
	ff := &fakeForwarder{}
	pm := NewPortManager(nil, ff, log.New(io.Discard, "", 0))
	ctx := context.Background()

	pm.ApplyStart(ctx, "abcdef1234567890", []PortBinding{
		{HostBind: "127.0.0.1", HostPort: 8080, GuestPort: 8080, Proto: "tcp"},
	})
	if len(ff.forwarded) != 1 || ff.forwarded[0].HostPort != 8080 {
		t.Fatalf("expected 8080 forwarded, got %+v", ff.forwarded)
	}

	pm.Resync(ctx)
	if len(ff.forwarded) != 2 {
		t.Fatalf("expected resync to re-apply forward, got %d", len(ff.forwarded))
	}

	pm.ApplyStop(ctx, "abcdef1234567890")
	if len(ff.cancelled) != 1 || ff.cancelled[0].HostPort != 8080 {
		t.Fatalf("expected 8080 cancelled, got %+v", ff.cancelled)
	}
}
