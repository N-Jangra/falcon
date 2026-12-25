package tunnel

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/njangra/falcon-tunnel/internal/auth"
	"github.com/njangra/falcon-tunnel/internal/config"
	"github.com/njangra/falcon-tunnel/internal/stats"
	"github.com/njangra/falcon-tunnel/internal/web"
	"github.com/sirupsen/logrus"
)

// startTunnel runs a fake FTP server, a tunnel server and a client with the
// default limits.
func startTunnel(tb testing.TB, change ...func(*config.Config)) (*Server, *Client, string) {
	tb.Helper()
	listen := func() net.Listener {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			tb.Fatal(err)
		}
		tb.Cleanup(func() { ln.Close() })
		return ln
	}
	ftpLn, serverLn, free := listen(), listen(), listen()
	local := free.Addr().String()
	free.Close()
	go fakeFTP(ftpLn, make(chan string, 1000))

	hash, err := auth.HashPassword("secret")
	if err != nil {
		tb.Fatal(err)
	}
	cfg := config.Default()
	cfg.Server.FTPServerAddr = ftpLn.Addr().String()
	cfg.Client.TunnelAddr = serverLn.Addr().String()
	_, port, _ := net.SplitHostPort(local)
	cfg.Client.LocalFTPPort, _ = strconv.Atoi(port)
	cfg.Client.Password = "secret"
	cfg.Client.Heartbeat = time.Second
	cfg.Auth = config.AuthConfig{Enabled: true, PasswordHash: hash}

	for _, f := range change {
		f(&cfg)
	}

	log := logrus.New()
	log.SetOutput(io.Discard)
	server, client := NewServer(cfg, nil, log), NewClient(cfg, log, nil)
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _ = server.Serve(ctx, serverLn) }()
	go func() { defer wg.Done(); _ = client.Start(ctx) }()
	tb.Cleanup(func() { cancel(); wg.Wait() })
	eventually(tb, "client", func() bool {
		c, err := net.Dial("tcp", local)
		if err == nil {
			c.Close()
		}
		return err == nil
	})
	return server, client, local
}

// download logs in, fetches the fake server's 1 MiB file and leaves.
func download(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	r := bufio.NewReader(conn)
	expect := func(code string) (string, error) {
		line, err := r.ReadString('\n')
		if err != nil || !strings.HasPrefix(line, code) {
			return "", fmt.Errorf("want %s, got %q (%v)", code, line, err)
		}
		return line, nil
	}
	if _, err := expect("220"); err != nil {
		return err
	}
	fmt.Fprint(conn, "EPSV\r\n")
	line, err := expect("229")
	if err != nil {
		return err
	}
	port, _, _ := passivePort(line)
	data, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return err
	}
	defer data.Close()
	fmt.Fprint(conn, "RETR big\r\n")
	if _, err := expect("150"); err != nil {
		return err
	}
	if n, err := io.Copy(io.Discard, data); err != nil || n != 1<<20 {
		return fmt.Errorf("download: %d bytes, %v", n, err)
	}
	_, err = expect("226")
	return err
}

func usage() (goroutines, files int, heap uint64) {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	open, _ := os.ReadDir("/proc/self/fd") // Linux; 0 elsewhere
	return runtime.NumGoroutine(), len(open), m.HeapAlloc
}

// 60 sessions transferring at once, several times over, leaving nothing behind.
func TestLoadAndLeaks(t *testing.T) {
	const sessions, rounds = 60, 5
	server, client, addr := startTunnel(t)
	round := func() {
		errs := make(chan error, sessions)
		for range sessions {
			go func() { errs <- download(addr) }()
		}
		for range sessions {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
		eventually(t, "connections to close", func() bool {
			s := server.Stats().Snapshot()
			c := client.Stats().Snapshot()
			return len(s.Connections)+len(c.Connections) == 0
		})
		time.Sleep(200 * time.Millisecond)
	}
	round() // the first one fills buffers and caches
	g0, f0, h0 := usage()
	begin := time.Now()
	for range rounds - 1 {
		round()
	}
	g1, f1, h1 := usage()
	t.Logf("%d transfers in %v; goroutines %d->%d, files %d->%d, heap %d->%d KiB",
		(rounds-1)*sessions, time.Since(begin).Round(time.Millisecond), g0, g1, f0, f1, h0>>10, h1>>10)
	// The fake FTP server's sessions end a moment after the tunnel's.
	if g1 > g0+10 || f1 > f0+10 || h1 > h0+8<<20 {
		t.Error("something is left behind after each round")
	}

	s := server.Stats().Snapshot()
	want := uint64(sessions * rounds)
	if s.Transfers.Total != want || s.Transfers.Failed != 0 || s.BytesDown != int64(want)<<20 {
		t.Errorf("statistics: %+v", s.Transfers)
	}
}

func BenchmarkDownload(b *testing.B) {
	_, _, addr := startTunnel(b)
	b.SetBytes(1 << 20)
	for b.Loop() {
		if err := download(addr); err != nil {
			b.Fatal(err)
		}
	}
}

func TestStatusPages(t *testing.T) {
	server, _, addr := startTunnel(t)
	if err := download(addr); err != nil {
		t.Fatal(err)
	}
	pages := httptest.NewServer(web.Handler(web.Options{Stats: server.Stats(), Ready: server.Ready, Logger: logrus.New()}))
	defer pages.Close()
	get := func(path string) (int, []byte) {
		res, err := http.Get(pages.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, body
	}
	for _, path := range []string{"/healthz", "/readyz"} {
		if code, _ := get(path); code != 200 {
			t.Errorf("%s: %d", path, code)
		}
	}
	var s stats.Snapshot
	_, body := get("/stats")
	if err := json.Unmarshal(body, &s); err != nil || s.Transfers.Total != 1 || s.BytesDown != 1<<20 {
		t.Errorf("%s %v", body, err)
	}
	server.cfg.Server.FTPServerAddr = "127.0.0.1:1"
	if code, _ := get("/readyz"); code != 503 {
		t.Errorf("readyz without ftp: %d", code)
	}
}
