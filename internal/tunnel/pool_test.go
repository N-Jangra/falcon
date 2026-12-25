package tunnel

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"testing"
	"time"
)

// greeter greets each connection, then echoes a line.
func greeter(t *testing.T, greeting string) (addr string, accepted chan net.Conn) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	accepted = make(chan net.Conn, 16)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			fmt.Fprint(c, greeting)
			accepted <- c
		}
	}()
	return ln.Addr().String(), accepted
}

func readyCount(p *connPool) int { return p.drop(func(spare) bool { return false }) }

func eventually(t testing.TB, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out: " + what)
}

func TestPoolKeepsSparesReady(t *testing.T) {
	const greeting = "220-hello\r\n220 ready\r\n"
	addr, accepted := greeter(t, greeting)
	p := newConnPool(addr, time.Second, 0, 2, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); p.maintain(ctx) }()

	eventually(t, "a spare", func() bool { return readyCount(p) == 1 })
	first := <-accepted

	conn, err := p.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// The greeting read in advance is still delivered.
	r := bufio.NewReader(conn)
	for _, want := range []string{"220-hello\r\n", "220 ready\r\n"} {
		if line, err := r.ReadString('\n'); line != want {
			t.Fatalf("%q %v", line, err)
		}
	}
	fmt.Fprint(first, "200 same connection\r\n")
	if line, _ := r.ReadString('\n'); line != "200 same connection\r\n" {
		t.Fatalf("%q", line)
	}
	p.Release(conn)

	// A spare the server has closed is not handed out.
	eventually(t, "a refill", func() bool { return readyCount(p) == 1 })
	(<-accepted).Close()
	time.Sleep(50 * time.Millisecond)
	conn, err = p.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(conn).ReadString('\n'); line != "220-hello\r\n" {
		t.Fatalf("dead spare: %q %v", line, err)
	}
	p.Release(conn)

	cancel()
	<-done
	if n := readyCount(p); n != 0 {
		t.Fatalf("%d spares left open", n)
	}
}

func TestPoolRefusesABadGreeting(t *testing.T) {
	addr, _ := greeter(t, "421 busy\r\n")
	p := newConnPool(addr, time.Second, 0, 1, 1)
	if _, err := p.newSpare(context.Background()); err == nil {
		t.Fatal("a 421 greeting was kept")
	}
}

func TestPoolLimit(t *testing.T) {
	addr, _ := greeter(t, "220 ready\r\n")
	p := newConnPool(addr, time.Second, 0, 1, 0)
	conn, err := p.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := p.Acquire(ctx); err == nil {
		t.Fatal("limit ignored")
	}
	p.Release(conn)
	conn, err = p.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p.Release(conn)
}
