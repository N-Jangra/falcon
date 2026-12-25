package stats

import (
	"context"
	"errors"
	"github.com/sirupsen/logrus"
	"strings"
	"testing"
	"time"
)

func TestCounts(t *testing.T) {
	c := New()
	s := c.Open(Session, "a:1")
	x := c.Open(Transfer, "a:2")
	x.Up(10)
	x.Down(20)
	c.LoginFailed()
	c.Reject()
	c.DialFailed()

	now := c.Snapshot()
	if now.Sessions.Active != 1 || now.Transfers.Active != 1 || len(now.Connections) != 2 ||
		now.Connections[1].BytesDown != 20 || now.LoginFailures != 1 || now.Rejected != 1 || now.DialFailures != 1 {
		t.Fatalf("%+v", now)
	}
	if f := x.Close(errors.New("broken")); f["bytes_up"] != int64(10) {
		t.Fatalf("%v", f)
	}
	x.Close(nil) // closing twice counts once
	s.Close(nil)
	end := c.Snapshot()
	if end.Transfers.Failed != 1 || end.Sessions.Failed != 0 || end.Transfers.Active != 0 ||
		end.Transfers.Total != 1 || end.BytesUp != 10 || end.Transfers.AverageSeconds < 0 {
		t.Fatalf("%+v", end)
	}

	c.sample(c.sampled.Add(2 * time.Second))
	if got := c.Snapshot(); got.BytesDownPerSec != 10 || got.BytesUpPerSec != 5 {
		t.Fatalf("rates %v %v", got.BytesUpPerSec, got.BytesDownPerSec)
	}
}

func TestRunLogsAndSamples(t *testing.T) {
	out := make(lines, 16)
	log := logrus.New()
	log.SetOutput(out)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	c := New()
	go func() { defer close(done); c.Run(ctx, log, 10*time.Millisecond) }()
	for !strings.Contains(<-out, "statistics") {
	}
	cancel()
	<-done
}

func TestKill(t *testing.T) {
	c := New()
	n := c.Open(Session, "a")
	if c.Kill(n.ID) || c.Kill(99) {
		t.Fatal("killed something with no way to end it")
	}
	killed := false
	n.OnKill(func() { killed = true })
	if !c.Kill(n.ID) || !killed {
		t.Fatal("not killed")
	}
}

type lines chan string

func (l lines) Write(p []byte) (int, error) {
	select {
	case l <- string(p):
	default:
	}
	return len(p), nil
}
