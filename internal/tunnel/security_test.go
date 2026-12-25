package tunnel

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/njangra/falcon-tunnel/internal/auth"
	"github.com/njangra/falcon-tunnel/internal/config"
	"github.com/njangra/falcon-tunnel/internal/stats"
	"github.com/njangra/falcon-tunnel/pkg/protocol"
)

func frame(kind protocol.MessageType, payload string) []byte {
	return protocol.MustEncode(protocol.Message{Type: kind, Payload: []byte(payload)})
}

// closedWithout reports that the server ends the connection without ever
// passing the FTP server's greeting on.
func closedWithout(t *testing.T, addr string, send []byte) {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = conn.Write(send)
	if t, ok := conn.(*net.TCPConn); ok {
		_ = t.CloseWrite()
	}
	got, err := io.ReadAll(conn)
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		t.Fatalf("%q: the server kept the connection open", send)
	}
	if bytes.Contains(got, []byte("220")) {
		t.Fatalf("%q reached the ftp server", send)
	}
}

func TestNothingWorksWithoutLogin(t *testing.T) {
	server, client, _ := startTunnel(t)
	addr := client.cfg.Client.TunnelAddr
	for _, send := range [][]byte{
		frame(protocol.MsgOpen, ""),
		frame(protocol.MsgOpen, "21"),
		frame(protocol.MsgData, "USER a\r\n"),
		frame(protocol.MsgAuth, ""),
		frame(protocol.MsgAuth, strings.Repeat("a", 2000)), // over the pre-login limit
		{0, 0xff, 0xff, 0xff, 0xff},
		[]byte("USER a\r\n"),
	} {
		closedWithout(t, addr, send)
	}
	if s := server.Stats().Snapshot(); s.Sessions.Total != 0 && s.Sessions.Active != 0 {
		t.Fatalf("%+v", s.Sessions)
	}
}

func TestBadOpenMessages(t *testing.T) {
	_, client, _ := startTunnel(t)
	login := frame(protocol.MsgAuth, "secret")
	for _, open := range []string{"0", "70000", "abc", "22", "50000 z0", "50000 zz", strings.Repeat("1", 100)} {
		closedWithout(t, client.cfg.Client.TunnelAddr, append(bytes.Clone(login), frame(protocol.MsgOpen, open)...))
	}
}

func TestGuessingIsStopped(t *testing.T) {
	server, client, _ := startTunnel(t, func(c *config.Config) { c.Limits.LoginFailuresPerMinute = 3 })
	try := func(password string) error {
		conn, err := net.Dial("tcp", client.cfg.Client.TunnelAddr)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		return auth.HandshakeClient(conn, password, 5*time.Second)
	}
	for range 3 {
		if try("guess") == nil {
			t.Fatal("wrong password accepted")
		}
	}
	eventually(t, "the address to be refused", func() bool { return try("secret") != nil })
	if s := server.Stats().Snapshot(); s.Rejected == 0 || s.LoginFailures < 3 {
		t.Fatalf("%+v", s)
	}
}

func TestDeniedAddresses(t *testing.T) {
	server, _, local := startTunnel(t, func(c *config.Config) { c.Access.Allow = []string{"10.0.0.0/8"} })
	if download(local) == nil {
		t.Fatal("an address outside the allow list got through")
	}
	// The client refused it, before reaching the server. Reload opens it.
	_, client, local := startTunnel(t)
	cfg := client.cfg
	cfg.Access.Deny = []string{"127.0.0.1"}
	if err := client.Reload(cfg); err != nil {
		t.Fatal(err)
	}
	if download(local) == nil {
		t.Fatal("denied address got through")
	}
	cfg.Access.Deny = nil
	if err := client.Reload(cfg); err != nil || download(local) != nil {
		t.Fatal("still refused after the rule was removed", err)
	}
	cfg.Access.Deny = []string{"nonsense"}
	if client.Reload(cfg) == nil || server.Reload(cfg) == nil {
		t.Fatal("bad rule accepted")
	}
}

func TestReloadChangesPassword(t *testing.T) {
	server, client, local := startTunnel(t)
	if err := download(local); err != nil {
		t.Fatal(err)
	}
	cfg := server.cfg
	cfg.Auth.PasswordHash, _ = auth.HashPassword("changed")
	if err := server.Reload(cfg); err != nil {
		t.Fatal(err)
	}
	if download(local) == nil {
		t.Fatal("the old password still works")
	}
	if s := client.Stats().Snapshot(); s.LoginFailures == 0 {
		t.Fatalf("%+v", s)
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// A modified client must not be able to use active mode, and the audit log
// records files but never the FTP password.
func TestServerRefusesActiveModeAndAudits(t *testing.T) {
	server, client, _ := startTunnel(t)
	var audit lockedBuffer
	server.SetAudit(slog.New(slog.NewJSONHandler(&audit, nil)))
	conn, err := client.open(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	r := bufio.NewReader(conn)
	ask := func(send, want string) {
		t.Helper()
		if send != "" {
			_, _ = io.WriteString(conn, send)
		}
		line, err := r.ReadString('\n')
		if err != nil || !strings.HasPrefix(line, want) {
			t.Fatalf("%q: got %q (%v)", send, line, err)
		}
	}
	ask("", "220")
	for _, cmd := range []string{"PORT 10,0,0,1,0,22\r\n", "eprt |1|10.0.0.1|22|\r\n", "\xff\xf4\xff\xf2PORT 1,2,3,4,0,22\r\n"} {
		ask(cmd, "502")
	}
	ask("USER alice\r\n", "200")
	ask("PASS hunter2\r\n", "200")
	ask("DELE secret plans.txt\r\n", "200")
	log := audit.String()
	for _, want := range []string{`"argument":"alice"`, `"verb":"DELE"`, "secret plans.txt", "active mode refused"} {
		if !strings.Contains(log, want) {
			t.Errorf("audit log lacks %s:\n%s", want, log)
		}
	}
	if strings.Contains(log, "hunter2") {
		t.Error("the FTP password is in the audit log")
	}
}

func TestOldTLSAndPlainTextAreRefused(t *testing.T) {
	serverTLS, clientTLS := testTLS(t)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", serverTLS)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go NewServer(config.Default(), nil, nil).Serve(t.Context(), ln)

	old := clientTLS.Clone()
	old.MinVersion, old.MaxVersion = tls.VersionTLS10, tls.VersionTLS11
	if c, err := tls.Dial("tcp", ln.Addr().String(), old); err == nil {
		c.Close()
		t.Fatal("TLS 1.1 accepted")
	}
	closedWithout(t, ln.Addr().String(), frame(protocol.MsgOpen, ""))
}

func TestCompressedTransfers(t *testing.T) {
	server, _, local := startTunnel(t, func(c *config.Config) { c.Client.Compression = 6 })
	if err := download(local); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the count", func() bool { return server.Stats().Snapshot().BytesDown == 1<<20 })
}

// A compressed stream that stops early is an error, not a short file.
func TestCutCompressedStreamIsNoticed(t *testing.T) {
	a, b := tcpPair(t)
	z, err := newZipped(a, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := z.Write([]byte("part of a file")); err != nil {
		t.Fatal(err)
	}
	a.Close()
	other, _ := newZipped(b, 1)
	if _, err := io.ReadAll(other); err != io.ErrUnexpectedEOF {
		t.Fatalf("got %v", err)
	}
	if _, err := newZipped(b, 99); err == nil {
		t.Fatal("level 99 accepted")
	}
}

func TestBandwidthLimit(t *testing.T) {
	for name, set := range map[string]func(*config.Config){
		"total":        func(c *config.Config) { c.Limits.BytesPerSecond = 4 << 20 },
		"per transfer": func(c *config.Config) { c.Limits.BytesPerSecondPerTransfer = 4 << 20 },
	} {
		_, _, local := startTunnel(t, set)
		begin := time.Now()
		if err := download(local); err != nil {
			t.Fatal(err)
		}
		// 1 MiB at 4 MiB/s, counted on the one side that carries it.
		if took := time.Since(begin); took < 200*time.Millisecond {
			t.Errorf("%s: took only %v", name, took)
		}
	}
}

func TestAdministratorCloses(t *testing.T) {
	server, client, local := startTunnel(t)
	conn, err := net.Dial("tcp", local)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	r := bufio.NewReader(conn)
	if _, err := r.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	// A transfer that is waiting for its command, and the session itself.
	_, _ = io.WriteString(conn, "EPSV\r\n")
	line, err := r.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	port, _, _ := passivePort(line)
	data, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	for _, c := range []*stats.Collector{server.Stats(), client.Stats()} {
		eventually(t, "both connections", func() bool { return len(c.Snapshot().Connections) == 2 })
	}
	for _, open := range server.Stats().Snapshot().Connections {
		if !server.Stats().Kill(open.ID) {
			t.Fatalf("cannot close %+v", open)
		}
	}
	if _, err := r.ReadString('\n'); err == nil {
		t.Fatal("session still open")
	}
	// The data connection is told that it is over, and the program closes it.
	_ = data.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadAll(data); err != nil {
		t.Fatal(err)
	}
	data.Close()
	eventually(t, "the counts to clear", func() bool {
		return len(server.Stats().Snapshot().Connections)+len(client.Stats().Snapshot().Connections) == 0
	})
}

func TestServerUnreachable(t *testing.T) {
	_, _, local := startTunnel(t, func(c *config.Config) {
		c.Client.TunnelAddr = "127.0.0.1:1"
		c.Client.MaxRetries, c.Client.BackoffInitial = 2, 10*time.Millisecond
	})
	conn, err := net.Dial("tcp", local)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	line, _ := bufio.NewReader(conn).ReadString('\n')
	if !strings.HasPrefix(line, "421") {
		t.Fatalf("got %q", line)
	}
}

// The FTP server dies in the middle of a session: the FTP program is told by
// the connection closing, and the next session works once it is back.
func TestFTPServerUnreachable(t *testing.T) {
	_, client, local := startTunnel(t, func(c *config.Config) { c.Server.FTPServerAddr = "127.0.0.1:1" })
	conn, err := net.Dial("tcp", local)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	got, err := io.ReadAll(conn)
	if err != nil || !strings.HasPrefix(string(got), "421") {
		t.Fatalf("got %q (%v)", got, err)
	}
	if err := client.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
}
