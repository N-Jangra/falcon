package auth

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/njangra/falcon-tunnel/pkg/protocol"
)

// peer runs f at the other end of a pipe.
func peer(t *testing.T, f func(net.Conn)) net.Conn {
	a, b := net.Pipe()
	t.Cleanup(func() { a.Close(); b.Close() })
	go f(b)
	return a
}

func TestHandshakeRejectsWrongMessages(t *testing.T) {
	wrong := protocol.MustEncode(protocol.Message{Type: protocol.MsgData})
	server := peer(t, func(c net.Conn) { _, _ = c.Write(wrong) })
	if err := HandshakeServer(server, New(""), time.Second); !errors.Is(err, ErrInvalidResponse) {
		t.Errorf("server: %v", err)
	}
	client := peer(t, func(c net.Conn) {
		if _, err := protocol.Decode(c); err == nil {
			_, _ = c.Write(wrong)
		}
	})
	if err := HandshakeClient(client, "p", time.Second); !errors.Is(err, ErrInvalidResponse) {
		t.Errorf("client: %v", err)
	}
}

func TestHandshakeBrokenConnection(t *testing.T) {
	closed := func(c net.Conn) { c.Close() }
	if HandshakeServer(peer(t, closed), New(""), time.Second) == nil {
		t.Error("server: no error")
	}
	// Closed before the password is read, and after.
	if HandshakeClient(peer(t, closed), "p", time.Second) == nil {
		t.Error("client: no error")
	}
	hangUp := func(c net.Conn) {
		_, _ = protocol.Decode(c)
		c.Close()
	}
	if HandshakeClient(peer(t, hangUp), "p", time.Second) == nil {
		t.Error("client: no error without a reply")
	}
	send := func(c net.Conn) {
		_, _ = c.Write(protocol.MustEncode(protocol.Message{Type: protocol.MsgAuth}))
		c.Close()
	}
	if HandshakeServer(peer(t, send), New(""), time.Second) == nil {
		t.Error("server: no error when the reply cannot be sent")
	}
}

func TestTokenRandomness(t *testing.T) {
	if a, err := GenerateToken(8, nil); err != nil || len(a) != 16 {
		t.Fatalf("%q %v", a, err)
	}
	_, err := GenerateToken(8, func([]byte) (int, error) { return 0, io.ErrUnexpectedEOF })
	if !errors.Is(err, ErrTokenGeneration) {
		t.Fatal(err)
	}
}
