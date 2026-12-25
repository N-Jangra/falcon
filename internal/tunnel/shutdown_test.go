package tunnel

import (
	"bufio"
	"context"
	"crypto/tls"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/njangra/falcon-tunnel/internal/config"
	"github.com/sirupsen/logrus"
)

// testTLS makes a certificate and the settings for both ends.
func testTLS(t *testing.T) (server, client *tls.Config) {
	t.Helper()
	cert, key, err := config.GenerateSelfSigned("127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if os.WriteFile(certPath, cert, 0o600) != nil || os.WriteFile(keyPath, key, 0o600) != nil {
		t.Fatal("write certificate")
	}
	client, err = config.ClientTLSConfig(config.TLSConfig{Enabled: true, CAFile: certPath, ServerName: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	return mustServerTLSConfig(t, certPath, keyPath), client
}

func TestUnreachableFTPServerGetsAReply(t *testing.T) {
	ftp, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ftp.Addr().String()
	ftp.Close() // nothing listens here now

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	log := logrus.New()
	log.SetOutput(io.Discard)
	cfg := config.Config{
		Server: config.ServerConfig{FTPServerAddr: addr, Timeout: time.Second, PoolSize: 1},
		Client: config.ClientConfig{TunnelAddr: ln.Addr().String(), Timeout: time.Second},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go NewServer(cfg, nil, log).Serve(ctx, ln)

	conn, err := NewClient(cfg, log, nil).open(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "421 ") {
		t.Fatalf("got %q (%v)", line, err)
	}
}

// A shutdown waits for a running transfer, but not for longer than the limit.
func TestShutdownWaitsForTransfers(t *testing.T) {
	var tr transfers
	done := tr.start()
	begin := time.Now()
	go func() {
		time.Sleep(150 * time.Millisecond)
		done()
	}()
	tr.wait(5 * time.Second)
	if d := time.Since(begin); d < 150*time.Millisecond || d > 3*time.Second {
		t.Fatalf("waited %v", d)
	}

	defer tr.start()()
	begin = time.Now()
	tr.wait(100 * time.Millisecond)
	if d := time.Since(begin); d < 100*time.Millisecond || d > time.Second {
		t.Fatalf("limit: waited %v", d)
	}
}
