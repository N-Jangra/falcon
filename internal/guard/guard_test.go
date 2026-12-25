package guard

import (
	"net"
	"testing"
	"time"
)

func from(s string) net.Addr { return net.TCPAddrFromAddrPort(mustAddrPort(s)) }

func TestAllowAndDeny(t *testing.T) {
	g, err := New(Rules{Allow: []string{"10.0.0.0/8", "::1"}, Deny: []string{"10.0.0.5"}})
	if err != nil {
		t.Fatal(err)
	}
	for addr, ok := range map[string]bool{
		"10.1.2.3:1": true, "[::ffff:10.1.2.3]:1": true, "[::1]:1": true,
		"10.0.0.5:1": false, "192.168.0.1:1": false,
	} {
		if got := g.Admit(from(addr)) == ""; got != ok {
			t.Errorf("%s: admitted %v", addr, got)
		}
	}
	if err := g.Set(Rules{Deny: []string{"x"}}); err == nil {
		t.Error("bad rule accepted")
	}
	if g.Set(Rules{Allow: []string{"x"}}) == nil {
		t.Error("bad rule accepted")
	}
	if g.Admit(from("10.0.0.5:1")) == "" {
		t.Error("the old rules were lost")
	}
}

func TestRates(t *testing.T) {
	g, _ := New(Rules{ConnectionsPerMinute: 2, LoginFailuresPerMinute: 2})
	now := time.Now()
	g.now = func() time.Time { return now }
	a, b := from("1.1.1.1:1"), from("2.2.2.2:1")
	if g.Admit(a) != "" || g.Admit(a) != "" || g.Admit(a) == "" || g.Admit(b) != "" {
		t.Fatal("connection limit")
	}
	g.LoginFailed(b)
	g.LoginFailed(b)
	if !g.Blocked(b) || g.Admit(b) == "" || g.Blocked(a) {
		t.Fatal("login limit")
	}
	now = now.Add(time.Minute)
	if g.Blocked(b) || g.Admit(a) != "" {
		t.Fatal("limits did not end after a minute")
	}
}

func TestOldWindowsAreForgotten(t *testing.T) {
	g, _ := New(Rules{ConnectionsPerMinute: 1})
	now := time.Now()
	g.now = func() time.Time { return now }
	for i := range 10002 {
		g.Admit(&net.TCPAddr{IP: net.IPv4(10, byte(i>>16), byte(i>>8), byte(i)), Port: 1})
	}
	now = now.Add(time.Hour)
	g.Admit(from("1.1.1.1:1"))
	if len(g.seen) != 1 {
		t.Fatalf("%d kept", len(g.seen))
	}
}

func TestBucket(t *testing.T) {
	now := time.Now()
	b := NewBucket(1000)
	if d := b.delay(500, now); d != 500*time.Millisecond {
		t.Fatal(d)
	}
	if d := b.delay(500, now); d != time.Second {
		t.Fatal(d)
	}
	if b.Chunk(1<<20) != 512 || NewBucket(1<<20).Chunk(1<<20) != 104857 {
		t.Fatal("chunk")
	}
	stop := make(chan struct{})
	close(stop)
	begin := time.Now()
	b.Take(100000, stop)
	if time.Since(begin) > time.Second {
		t.Fatal("stop ignored")
	}
	b.SetRate(0)
	if b.delay(1<<30, now) != 0 || b.Chunk(77) != 77 {
		t.Fatal("0 must not limit")
	}
	begin = time.Now()
	NewBucket(1000).Take(20, nil)
	if time.Since(begin) < 15*time.Millisecond {
		t.Fatal("did not wait")
	}
}
