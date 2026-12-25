package tunnel

import (
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/njangra/falcon-tunnel/pkg/protocol"
)

// A command connection can be silent for a long time, and a network in between
// may drop it without telling either end. So it travels in frames, with
// heartbeats among them: the client sends one every interval, saying what the
// interval is, and the server answers. Either end that hears nothing for
// several intervals gives the connection up.
//
// Data connections stay unframed; idle_timeout covers them.
type frameConn struct {
	net.Conn
	answer bool          // the server's side
	silent time.Duration // longest wait for a frame; 0 means no limit
	rest   []byte

	writing sync.Mutex
	once    sync.Once
	closed  chan struct{}
}

const (
	missedBeats = 3
	chunk       = 32 << 10
)

func newServerFrames(conn net.Conn) *frameConn {
	return &frameConn{Conn: conn, answer: true, closed: make(chan struct{})}
}

// newClientFrames also starts the heartbeat, unless every is 0.
func newClientFrames(conn net.Conn, every time.Duration) *frameConn {
	f := &frameConn{Conn: conn, closed: make(chan struct{})}
	if every > 0 {
		f.silent = missedBeats * every
		go f.beat(every)
	}
	return f
}

func (f *frameConn) beat(every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if f.send(protocol.MsgHeartbeat, []byte(every.String())) != nil {
			return
		}
		select {
		case <-tick.C:
		case <-f.closed:
			return
		}
	}
}

func (f *frameConn) send(kind protocol.MessageType, payload []byte) error {
	frame, err := protocol.Encode(protocol.Message{Type: kind, Payload: payload})
	if err != nil {
		return err
	}
	f.writing.Lock()
	defer f.writing.Unlock()
	_, err = f.Conn.Write(frame)
	return err
}

func (f *frameConn) Read(p []byte) (int, error) {
	for len(f.rest) == 0 {
		if f.silent > 0 {
			_ = f.Conn.SetReadDeadline(time.Now().Add(f.silent))
		}
		msg, err := protocol.Decode(f.Conn)
		if err != nil {
			var timeout net.Error
			if errors.As(err, &timeout) && timeout.Timeout() {
				return 0, fmt.Errorf("no heartbeat for %v: %w", f.silent, err)
			}
			return 0, err
		}
		switch msg.Type {
		case protocol.MsgData:
			f.rest = msg.Payload
		case protocol.MsgHeartbeat:
			if !f.answer || len(msg.Payload) == 0 {
				continue
			}
			every, err := time.ParseDuration(string(msg.Payload))
			if err != nil || every <= 0 || every > time.Hour {
				return 0, errors.New("bad heartbeat interval")
			}
			f.silent = missedBeats * every
			if err := f.send(protocol.MsgHeartbeat, nil); err != nil {
				return 0, err
			}
		default:
			return 0, fmt.Errorf("unexpected message type %d", msg.Type)
		}
	}
	n := copy(p, f.rest)
	f.rest = f.rest[n:]
	return n, nil
}

func (f *frameConn) Write(p []byte) (int, error) {
	sent := 0
	for sent < len(p) {
		n := min(len(p)-sent, chunk)
		if err := f.send(protocol.MsgData, p[sent:sent+n]); err != nil {
			return sent, err
		}
		sent += n
	}
	return sent, nil
}

func (f *frameConn) Close() error {
	f.once.Do(func() { close(f.closed) })
	return f.Conn.Close()
}
