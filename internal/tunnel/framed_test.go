package tunnel

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func tcpPair(t *testing.T) (a, b net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	a, err = net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b, err = ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close(); b.Close() })
	return a, b
}

func TestHeartbeatKeepsAQuietConnection(t *testing.T) {
	a, b := tcpPair(t)
	client, server := newClientFrames(a, 30*time.Millisecond), newServerFrames(b)
	defer client.Close()

	fromClient := make(chan string, 1)
	go func() {
		buf := make([]byte, 16)
		n, _ := server.Read(buf)
		fromClient <- string(buf[:n])
		_, _ = server.Read(buf) // keeps answering heartbeats
	}()
	reply := make(chan error, 1)
	big := strings.Repeat("y", 3*chunk+7)
	go func() {
		got := make([]byte, len(big))
		_, err := io.ReadFull(client, got)
		if err == nil && string(got) != big {
			err = io.ErrUnexpectedEOF
		}
		reply <- err
	}()

	time.Sleep(400 * time.Millisecond) // well past three intervals
	if _, err := client.Write([]byte("still here")); err != nil {
		t.Fatal(err)
	}
	if got := <-fromClient; got != "still here" {
		t.Fatalf("got %q", got)
	}
	if _, err := server.Write([]byte(big)); err != nil {
		t.Fatal(err)
	}
	if err := <-reply; err != nil {
		t.Fatal(err)
	}
}

func TestSilentPeerIsGivenUp(t *testing.T) {
	a, _ := tcpPair(t) // the other end never reads or writes
	client := newClientFrames(a, 30*time.Millisecond)
	defer client.Close()
	begin := time.Now()
	_, err := client.Read(make([]byte, 1))
	if err == nil || !strings.Contains(err.Error(), "heartbeat") || time.Since(begin) > 2*time.Second {
		t.Fatalf("%v after %v", err, time.Since(begin))
	}
}

func TestBadFramesAreRefused(t *testing.T) {
	for name, send := range map[string]string{
		"interval": "\x04\x00\x00\x00\x02-1",
		"type":     "\x00\x00\x00\x00\x00",
	} {
		a, b := tcpPair(t)
		go func() { _, _ = io.WriteString(a, send) }()
		server := newServerFrames(b)
		_ = server.SetReadDeadline(time.Now().Add(time.Second))
		if _, err := server.Read(make([]byte, 1)); err == nil {
			t.Errorf("bad %s accepted", name)
		}
	}
}
