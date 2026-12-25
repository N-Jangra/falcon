package tunnel

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

// connPool limits the FTP command connections in use at once, and can keep a
// few opened in advance so that a new session need not wait for one.
//
// A used connection is never handed out again: it is logged in as whoever used
// it.
type connPool struct {
	target    string
	timeout   time.Duration
	keepAlive time.Duration
	sem       chan struct{}

	spares int // how many to keep ready
	wake   chan struct{}
	mu     sync.Mutex
	ready  []spare
}

type spare struct {
	conn     net.Conn
	greeting []byte
	since    time.Time
}

// FTP servers drop connections that do not log in, so spares are replaced.
const spareLife = 30 * time.Second

func newConnPool(target string, timeout, keepAlive time.Duration, maxSize, spares int) *connPool {
	if maxSize <= 0 {
		maxSize = 1
	}
	return &connPool{
		target:    target,
		timeout:   timeout,
		keepAlive: keepAlive,
		sem:       make(chan struct{}, maxSize),
		spares:    spares,
		wake:      make(chan struct{}, 1),
	}
}

func (p *connPool) dial(ctx context.Context) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: p.timeout, KeepAlive: p.keepAlive}
	return dialer.DialContext(ctx, "tcp", p.target)
}

func (p *connPool) Acquire(ctx context.Context) (net.Conn, error) {
	select {
	case p.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	if conn := p.takeSpare(); conn != nil {
		return conn, nil
	}
	conn, err := p.dial(ctx)
	if err != nil {
		p.releaseToken()
		return nil, err
	}
	return conn, nil
}

// maintain keeps the spares filled until ctx ends, then closes them.
func (p *connPool) maintain(ctx context.Context) {
	if p.spares <= 0 {
		return
	}
	tick := time.NewTicker(spareLife / 6)
	defer tick.Stop()
	for {
		p.refill(ctx)
		select {
		case <-ctx.Done():
			p.drop(func(spare) bool { return true })
			return
		case <-tick.C:
		case <-p.wake:
		}
	}
}

func (p *connPool) drop(old func(spare) bool) (left int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	kept := p.ready[:0]
	for _, s := range p.ready {
		if old(s) {
			_ = s.conn.Close()
		} else {
			kept = append(kept, s)
		}
	}
	p.ready = kept
	return len(kept)
}

func (p *connPool) refill(ctx context.Context) {
	have := p.drop(func(s spare) bool { return time.Since(s.since) > spareLife })
	for ; have < p.spares && ctx.Err() == nil; have++ {
		s, err := p.newSpare(ctx)
		if err != nil {
			return // try again on the next tick
		}
		p.mu.Lock()
		p.ready = append(p.ready, s)
		p.mu.Unlock()
	}
}

// newSpare opens a connection and reads its greeting.
func (p *connPool) newSpare(ctx context.Context) (spare, error) {
	conn, err := p.dial(ctx)
	if err != nil {
		return spare{}, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetReadDeadline(time.Now().Add(p.timeout))
	r := bufio.NewReader(conn)
	var greeting bytes.Buffer
	for greeting.Len() < 64<<10 {
		line, err := r.ReadString('\n')
		greeting.WriteString(line)
		if err != nil || !strings.HasPrefix(line, "220") && greeting.Len() == len(line) {
			break
		}
		if strings.HasPrefix(line, "220 ") {
			_ = conn.SetReadDeadline(time.Time{})
			return spare{conn: conn, greeting: greeting.Bytes(), since: time.Now()}, nil
		}
	}
	_ = conn.Close()
	return spare{}, errors.New("no greeting from the ftp server")
}

// takeSpare returns a spare that is still open, or nil.
func (p *connPool) takeSpare() net.Conn {
	for {
		p.mu.Lock()
		if len(p.ready) == 0 {
			p.mu.Unlock()
			return nil
		}
		s := p.ready[0]
		p.ready = p.ready[1:]
		p.mu.Unlock()

		select {
		case p.wake <- struct{}{}:
		default:
		}

		// Silence means it is alive; data or an end means it is being closed.
		_ = s.conn.SetReadDeadline(time.Now().Add(time.Millisecond))
		_, err := s.conn.Read(make([]byte, 1))
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() {
			_ = s.conn.SetReadDeadline(time.Time{})
			return &greetedConn{s.conn, io.MultiReader(bytes.NewReader(s.greeting), s.conn)}
		}
		_ = s.conn.Close()
	}
}

// greetedConn gives the greeting, already read, before the rest.
type greetedConn struct {
	net.Conn
	r io.Reader
}

func (g *greetedConn) Read(p []byte) (int, error) { return g.r.Read(p) }

func (p *connPool) Release(conn net.Conn) {
	if conn != nil {
		_ = conn.Close()
	}
	p.releaseToken()
}

func (p *connPool) releaseToken() {
	select {
	case <-p.sem:
	default:
	}
}
