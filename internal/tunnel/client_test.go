package tunnel

import (
	"context"
	"crypto/tls"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/njangra/falcon-tunnel/internal/auth"
	"github.com/njangra/falcon-tunnel/internal/config"
	"github.com/sirupsen/logrus"
)

func TestClientEndToEndEcho(t *testing.T) {
	// Fake FTP echo server
	ftpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ftp listen: %v", err)
	}
	defer ftpLn.Close()
	notify := make(chan []byte, 1)
	go acceptAndEcho(ftpLn, notify)

	// Tunnel server
	serverLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("server listen: %v", err)
	}
	defer serverLn.Close()

	hash, err := auth.HashPassword("secret")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	serverCfg := config.Config{
		Server: config.ServerConfig{
			ListenAddr:     serverLn.Addr().String(),
			FTPServerAddr:  ftpLn.Addr().String(),
			MaxConnections: 10,
			Timeout:        2 * time.Second,
		},
		Auth: config.AuthConfig{
			Enabled:      true,
			PasswordHash: hash,
		},
		Log: config.LogConfig{
			Level:  "debug",
			Format: "text",
		},
	}

	serverLogger := logrus.New()
	serverLogger.SetLevel(logrus.DebugLevel)
	server := NewServer(serverCfg, nil, serverLogger)
	serverCtx, serverCancel := context.WithCancel(context.Background())
	defer serverCancel()
	go func() {
		_ = server.Serve(serverCtx, serverLn)
	}()

	// Pick local port for client listener.
	localPort := pickFreePort(t)

	clientCfg := config.Config{
		Client: config.ClientConfig{
			TunnelAddr:   serverLn.Addr().String(),
			LocalFTPPort: localPort,
			Timeout:      2 * time.Second,
			Password:     "secret",
		},
		Auth: config.AuthConfig{
			Enabled: true,
		},
		Log: config.LogConfig{
			Level:  "debug",
			Format: "text",
		},
	}

	client := NewClient(clientCfg, logrus.New(), nil)
	clientCtx, clientCancel := context.WithCancel(context.Background())
	defer clientCancel()
	go func() {
		_ = client.Start(clientCtx)
	}()

	// Wait briefly for client listener to start.
	time.Sleep(100 * time.Millisecond)

	// Simulate FTP client connecting to local listener.
	ftpClient, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(localPort)))
	if err != nil {
		t.Fatalf("ftp client dial: %v", err)
	}
	defer ftpClient.Close()
	_ = ftpClient.SetDeadline(time.Now().Add(2 * time.Second))

	payload := []byte("hello through tunnel\r\n")
	if _, err := ftpClient.Write(payload); err != nil {
		t.Fatalf("write payload: %v", err)
	}

	select {
	case got := <-notify:
		if string(got) != string(payload) {
			t.Fatalf("ftp server saw unexpected data %q", got)
		}
	case <-time.After(time.Second):
		t.Fatalf("ftp server did not receive data")
	}

	buf := make([]byte, len(payload))
	if _, err := ftpClient.Read(buf); err != nil {
		t.Fatalf("read response: %v", err)
	}
	if string(buf) != string(payload) {
		t.Fatalf("expected echo %q got %q", payload, buf)
	}
}

func TestClientEndToEndEchoTLS(t *testing.T) {
	// Fake FTP echo server
	ftpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ftp listen: %v", err)
	}
	defer ftpLn.Close()
	notifyTLS := make(chan []byte, 1)
	go acceptAndEcho(ftpLn, notifyTLS)

	// TLS assets
	cert, key, err := config.GenerateSelfSigned("127.0.0.1", time.Hour)
	if err != nil {
		t.Fatalf("self-signed: %v", err)
	}
	dir := t.TempDir()
	certPath := filepath.Join(dir, "cert.pem")
	keyPath := filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certPath, cert, 0o644); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	if err := os.WriteFile(keyPath, key, 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}

	// Tunnel server
	serverLn, err := tls.Listen("tcp", "127.0.0.1:0", mustServerTLSConfig(t, certPath, keyPath))
	if err != nil {
		t.Fatalf("server listen tls: %v", err)
	}
	defer serverLn.Close()

	hash, err := auth.HashPassword("secret")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	serverCfg := config.Config{
		Server: config.ServerConfig{
			ListenAddr:     serverLn.Addr().String(),
			FTPServerAddr:  ftpLn.Addr().String(),
			MaxConnections: 10,
			Timeout:        2 * time.Second,
		},
		Auth: config.AuthConfig{
			Enabled:      true,
			PasswordHash: hash,
		},
		TLS: config.TLSConfig{
			Enabled:  true,
			CertFile: certPath,
			KeyFile:  keyPath,
		},
		Log: config.LogConfig{
			Level:  "error",
			Format: "text",
		},
	}

	server := NewServer(serverCfg, nil, logrus.New())
	serverCtx, serverCancel := context.WithCancel(context.Background())
	defer serverCancel()
	go func() {
		_ = server.Serve(serverCtx, serverLn)
	}()

	localPort := pickFreePort(t)

	clientCfg := config.Config{
		Client: config.ClientConfig{
			TunnelAddr:   serverLn.Addr().String(),
			LocalFTPPort: localPort,
			Timeout:      2 * time.Second,
			Password:     "secret",
		},
		Auth: config.AuthConfig{
			Enabled: true,
		},
		TLS: config.TLSConfig{
			Enabled:    true,
			CAFile:     certPath,
			ServerName: "127.0.0.1",
		},
		Log: config.LogConfig{
			Level:  "error",
			Format: "text",
		},
	}

	clientTLS, err := config.ClientTLSConfig(clientCfg.TLS)
	if err != nil {
		t.Fatalf("client tls config: %v", err)
	}

	clientLogger := logrus.New()
	clientLogger.SetLevel(logrus.DebugLevel)
	client := NewClient(clientCfg, clientLogger, clientTLS)
	clientCtx, clientCancel := context.WithCancel(context.Background())
	defer clientCancel()
	go func() {
		_ = client.Start(clientCtx)
	}()

	time.Sleep(100 * time.Millisecond)

	ftpClient, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(localPort)))
	if err != nil {
		t.Fatalf("ftp client dial: %v", err)
	}
	defer ftpClient.Close()
	_ = ftpClient.SetDeadline(time.Now().Add(2 * time.Second))

	payload := []byte("hello through tls tunnel\r\n")
	if _, err := ftpClient.Write(payload); err != nil {
		t.Fatalf("write payload: %v", err)
	}

	select {
	case got := <-notifyTLS:
		if string(got) != string(payload) {
			t.Fatalf("ftp server saw unexpected data %q", got)
		}
	case <-time.After(time.Second):
		t.Fatalf("ftp server did not receive data (tls)")
	}

	buf := make([]byte, len(payload))
	if _, err := ftpClient.Read(buf); err != nil {
		t.Fatalf("read response: %v", err)
	}
	if string(buf) != string(payload) {
		t.Fatalf("expected echo %q got %q", payload, buf)
	}
}

func TestClientReconnectsAfterServerStarts(t *testing.T) {
	// Reserve server addr but start later.
	serverAddr := "127.0.0.1:0"
	listener, err := net.Listen("tcp", serverAddr)
	if err != nil {
		t.Fatalf("listen temp: %v", err)
	}
	serverAddr = listener.Addr().String()
	listener.Close()

	localPort := pickFreePort(t)

	clientCfg := config.Config{
		Client: config.ClientConfig{
			TunnelAddr:     serverAddr,
			LocalFTPPort:   localPort,
			Timeout:        500 * time.Millisecond,
			Password:       "secret",
			MaxRetries:     5,
			BackoffInitial: 100 * time.Millisecond,
			BackoffMax:     300 * time.Millisecond,
		},
		Auth: config.AuthConfig{Enabled: false},
		Log:  config.LogConfig{Level: "error", Format: "text"},
	}

	client := NewClient(clientCfg, logrus.New(), nil)
	clientCtx, clientCancel := context.WithCancel(context.Background())
	defer clientCancel()
	go func() {
		_ = client.Start(clientCtx)
	}()

	time.Sleep(100 * time.Millisecond)

	// Start fake FTP server and tunnel server now.
	ftpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ftp listen: %v", err)
	}
	defer ftpLn.Close()
	notify := make(chan []byte, 1)
	go acceptAndEcho(ftpLn, notify)

	serverLn, err := net.Listen("tcp", serverAddr)
	if err != nil {
		t.Fatalf("server listen late: %v", err)
	}
	defer serverLn.Close()

	serverCfg := config.Config{
		Server: config.ServerConfig{
			ListenAddr:     serverLn.Addr().String(),
			FTPServerAddr:  ftpLn.Addr().String(),
			MaxConnections: 5,
			Timeout:        1 * time.Second,
			IdleTimeout:    2 * time.Second,
			PoolSize:       5,
		},
		Auth: config.AuthConfig{Enabled: false},
		Log:  config.LogConfig{Level: "error", Format: "text"},
	}
	server := NewServer(serverCfg, nil, logrus.New())
	serverCtx, serverCancel := context.WithCancel(context.Background())
	defer serverCancel()
	go func() {
		_ = server.Serve(serverCtx, serverLn)
	}()

	// Allow client to retry and connect.
	time.Sleep(300 * time.Millisecond)

	ftpClient, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(localPort)))
	if err != nil {
		t.Fatalf("ftp client dial: %v", err)
	}
	defer ftpClient.Close()
	_ = ftpClient.SetDeadline(time.Now().Add(2 * time.Second))

	msg := []byte("retry-success\r\n")
	if _, err := ftpClient.Write(msg); err != nil {
		t.Fatalf("write: %v", err)
	}
	select {
	case <-notify:
	case <-time.After(time.Second):
		t.Fatalf("ftp server did not receive data after reconnect")
	}
	buf := make([]byte, len(msg))
	if _, err := ftpClient.Read(buf); err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(buf) != string(msg) {
		t.Fatalf("expected %q got %q", msg, buf)
	}
}

func pickFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("pick free port: %v", err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func mustServerTLSConfig(t *testing.T, certPath, keyPath string) *tls.Config {
	t.Helper()
	cfg, err := config.ServerTLSConfig(config.TLSConfig{
		Enabled:  true,
		CertFile: certPath,
		KeyFile:  keyPath,
	})
	if err != nil {
		t.Fatalf("server tls config: %v", err)
	}
	return cfg
}
