// Package stats counts what a tunnel program is doing. Everything is kept in
// memory and starts again from zero with the program.
package stats

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sirupsen/logrus"
)

// The kinds of connection.
const (
	Session  = "session"  // an FTP command connection
	Transfer = "transfer" // a listing, download or upload
)

// Totals counts connections of one kind.
type Totals struct {
	Active         int     `json:"active"`
	Total          uint64  `json:"total"`
	Failed         uint64  `json:"failed"`
	AverageSeconds float64 `json:"average_seconds"` // of those that ended

	spent time.Duration
}

// Snapshot is the state at one moment. Byte counts cover transfers only.
type Snapshot struct {
	UptimeSeconds   float64      `json:"uptime_seconds"`
	Sessions        Totals       `json:"sessions"`
	Transfers       Totals       `json:"transfers"`
	BytesUp         int64        `json:"bytes_up"`
	BytesDown       int64        `json:"bytes_down"`
	BytesUpPerSec   float64      `json:"bytes_up_per_second"`
	BytesDownPerSec float64      `json:"bytes_down_per_second"`
	LoginFailures   uint64       `json:"login_failures"`
	Rejected        uint64       `json:"rejected_connections"`
	DialFailures    uint64       `json:"dial_failures"`
	Connections     []Connection `json:"connections"`
}

// Connection describes one that is open.
type Connection struct {
	ID        uint64  `json:"id"`
	Kind      string  `json:"kind"`
	Remote    string  `json:"remote"`
	Seconds   float64 `json:"seconds"`
	BytesUp   int64   `json:"bytes_up"`
	BytesDown int64   `json:"bytes_down"`
}

// Collector gathers the counts. It is safe for concurrent use.
type Collector struct {
	up, down                             atomic.Int64
	loginFailures, rejected, dialFailure atomic.Uint64

	mu               sync.Mutex
	started          time.Time
	nextID           uint64
	open             map[uint64]*Conn
	totals           map[string]*Totals
	rateUp, rateDown float64
	sampled          time.Time
	lastUp, lastDown int64
}

// New returns an empty collector.
func New() *Collector {
	now := time.Now()
	return &Collector{
		started: now,
		sampled: now,
		open:    make(map[uint64]*Conn),
		totals:  map[string]*Totals{Session: {}, Transfer: {}},
	}
}

// Conn counts one connection.
type Conn struct {
	c        *Collector
	ID       uint64
	kind     string
	remote   string
	began    time.Time
	up, down atomic.Int64
	kill     func() // guarded by c.mu
}

// Open records a new connection of a kind.
func (c *Collector) Open(kind, remote string) *Conn {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	conn := &Conn{c: c, ID: c.nextID, kind: kind, remote: remote, began: time.Now()}
	c.open[conn.ID] = conn
	c.totals[kind].Total++
	return conn
}

// OnKill sets how an administrator ends this connection.
func (n *Conn) OnKill(kill func()) {
	n.c.mu.Lock()
	defer n.c.mu.Unlock()
	n.kill = kill
}

// Kill ends the connection with that id, if it is open.
func (c *Collector) Kill(id uint64) bool {
	c.mu.Lock()
	n := c.open[id]
	var kill func()
	if n != nil {
		kill = n.kill
	}
	c.mu.Unlock()
	if kill == nil {
		return false
	}
	kill()
	return true
}

// Up counts bytes going towards the FTP server.
func (n *Conn) Up(bytes int) {
	n.up.Add(int64(bytes))
	n.c.up.Add(int64(bytes))
}

// Down counts bytes coming from the FTP server.
func (n *Conn) Down(bytes int) {
	n.down.Add(int64(bytes))
	n.c.down.Add(int64(bytes))
}

// Close records the end and returns what to log about it.
func (n *Conn) Close(err error) logrus.Fields {
	took := time.Since(n.began)
	n.c.mu.Lock()
	if _, ok := n.c.open[n.ID]; ok {
		delete(n.c.open, n.ID)
		t := n.c.totals[n.kind]
		t.spent += took
		if err != nil {
			t.Failed++
		}
	}
	n.c.mu.Unlock()

	fields := logrus.Fields{"id": n.ID, "remote": n.remote, "duration": took.Round(time.Millisecond).String()}
	if n.kind == Transfer {
		fields["bytes_up"], fields["bytes_down"] = n.up.Load(), n.down.Load()
	}
	return fields
}

// LoginFailed counts a refused or broken login.
func (c *Collector) LoginFailed() { c.loginFailures.Add(1) }

// Reject counts a connection turned away.
func (c *Collector) Reject() { c.rejected.Add(1) }

// DialFailed counts a failure to reach the other side.
func (c *Collector) DialFailed() { c.dialFailure.Add(1) }

// sample works out the transfer rates since the last call.
func (c *Collector) sample(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	seconds := now.Sub(c.sampled).Seconds()
	if seconds <= 0 {
		return
	}
	up, down := c.up.Load(), c.down.Load()
	c.rateUp = float64(up-c.lastUp) / seconds
	c.rateDown = float64(down-c.lastDown) / seconds
	c.sampled, c.lastUp, c.lastDown = now, up, down
}

// Snapshot returns the current counts.
func (c *Collector) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := Snapshot{
		UptimeSeconds: time.Since(c.started).Seconds(),
		BytesUp:       c.up.Load(), BytesDown: c.down.Load(),
		BytesUpPerSec: c.rateUp, BytesDownPerSec: c.rateDown,
		LoginFailures: c.loginFailures.Load(), Rejected: c.rejected.Load(),
		DialFailures: c.dialFailure.Load(),
		Connections:  []Connection{},
	}
	for _, n := range c.open {
		s.Connections = append(s.Connections, Connection{
			ID: n.ID, Kind: n.kind, Remote: n.remote, Seconds: time.Since(n.began).Seconds(),
			BytesUp: n.up.Load(), BytesDown: n.down.Load(),
		})
	}
	slices.SortFunc(s.Connections, func(a, b Connection) int { return int(a.ID) - int(b.ID) })
	totals := func(kind string) Totals {
		t := *c.totals[kind]
		for _, n := range c.open {
			if n.kind == kind {
				t.Active++
			}
		}
		if ended := int(t.Total) - t.Active; ended > 0 {
			t.AverageSeconds = t.spent.Seconds() / float64(ended)
		}
		return t
	}
	s.Sessions, s.Transfers = totals(Session), totals(Transfer)
	return s
}

// The rates are averages over this long.
const sampleEvery = 5 * time.Second

// Run keeps the rates up to date until ctx ends, and logs a summary every
// logEvery if that is above 0.
func (c *Collector) Run(ctx context.Context, logger *logrus.Logger, logEvery time.Duration) {
	sample := time.NewTicker(sampleEvery)
	defer sample.Stop()
	var report <-chan time.Time
	if logEvery > 0 {
		t := time.NewTicker(logEvery)
		defer t.Stop()
		report = t.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-sample.C:
			c.sample(now)
		case <-report:
			s := c.Snapshot()
			logger.WithFields(logrus.Fields{
				"sessions": s.Sessions.Active, "transfers": s.Transfers.Active,
				"sessions_total": s.Sessions.Total, "transfers_total": s.Transfers.Total,
				"transfers_failed": s.Transfers.Failed,
				"bytes_up":         s.BytesUp, "bytes_down": s.BytesDown,
				"login_failures": s.LoginFailures, "rejected": s.Rejected,
			}).Info("statistics")
		}
	}
}
