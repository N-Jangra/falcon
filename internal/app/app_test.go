package app

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out: " + what)
}

func hashOf(t *testing.T, password string) string {
	t.Helper()
	var out bytes.Buffer
	if err := HashPassword(strings.NewReader(password+"\n"), &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out.String())
}

// Both programs from their arguments, with TLS, status pages, audit log, admin
// commands and a reload.
func TestProgramsAndAdmin(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := Certificate([]string{"-host", "127.0.0.1", "-days", "1", "-cert", cert, "-key", key}, io.Discard); err != nil {
		t.Fatal(err)
	}

	ftp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ftp.Close()
	go func() {
		for {
			c, err := ftp.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.WriteString(c, "220 ready\r\n"); _, _ = io.Copy(io.Discard, c); c.Close() }()
		}
	}()

	listen, local, pages, clientPages := freeAddr(t), freeAddr(t), freeAddr(t), freeAddr(t)
	_, port, _ := net.SplitHostPort(local)
	conf := filepath.Join(dir, "config.yaml")
	config := func(extra string) {
		write(t, conf, "server: {listen_addr: '"+listen+"', ftp_server_addr: '"+ftp.Addr().String()+"', shutdown_timeout: 0s}\n"+
			"client: {tunnel_addr: '"+listen+"', local_ftp_port: "+port+", password: pw, shutdown_timeout: 0s}\n"+
			"auth: {enabled: true, password_hash: '"+hashOf(t, "pw")+"'}\n"+
			"tls: {enabled: true, cert_file: '"+cert+"', key_file: '"+key+"', ca_file: '"+cert+"'}\n"+extra)
	}
	admin := "status: {password_hash: '" + hashOf(t, "boss") + "'}\n"
	config(admin)

	ctx, cancel := context.WithCancel(context.Background())
	hup := make(chan os.Signal, 1)
	done := make(chan error, 2)
	audit := filepath.Join(dir, "audit.log")
	go func() {
		done <- Server(ctx, []string{"--config", conf, "--status-listen", pages, "--dashboard", "true",
			"--access-log", audit, "--log-file", filepath.Join(dir, "server.log"), "--log-level", "error"}, hup)
	}()
	go func() {
		done <- Client(ctx, []string{"--config", conf, "--status-listen", clientPages, "--log-level", "error"}, "pw", nil)
	}()

	var session net.Conn
	until(t, "a session", func() bool {
		c, err := net.Dial("tcp", local)
		if err != nil {
			return false
		}
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		buf := make([]byte, 16)
		if n, _ := c.Read(buf); !strings.HasPrefix(string(buf[:n]), "220") {
			c.Close()
			return false
		}
		session = c
		return true
	})
	defer session.Close()

	run := func(password string, args ...string) (string, error) {
		var out bytes.Buffer
		err := Admin(append([]string{"-addr", pages}, args...), password, &out)
		return out.String(), err
	}
	if out, err := run("boss", "list"); err != nil || !strings.Contains(out, "session") {
		t.Fatalf("list: %q %v", out, err)
	}
	if out, err := run("boss", "stats"); err != nil || !strings.Contains(out, `"sessions"`) {
		t.Fatalf("stats: %q %v", out, err)
	}
	for _, args := range [][]string{{"list"}, {"nonsense"}, {"kill"}, {"kill", "999"}} {
		password := "boss"
		if args[0] == "list" {
			password = "wrong"
		}
		if _, err := run(password, args...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
	if out, err := run("boss", "reload"); err != nil || !strings.Contains(out, "reloaded") {
		t.Fatalf("reload: %q %v", out, err)
	}
	// A broken file keeps the old settings; a good one takes effect.
	config("nonsense: true\n")
	if _, err := run("boss", "reload"); err == nil {
		t.Fatal("broken file accepted")
	}
	hup <- syscall.SIGHUP
	config("status: {password_hash: '" + hashOf(t, "newboss") + "'}\n")
	hup <- syscall.SIGHUP
	until(t, "the new password", func() bool { _, err := run("newboss", "stats"); return err == nil })

	res, err := http.Get("http://" + clientPages + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if out, err := run("newboss", "kill", "1"); err != nil {
		t.Fatalf("kill: %q %v", out, err)
	}
	cancel()
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	log, _ := os.ReadFile(audit)
	if !strings.Contains(string(log), "session started") {
		t.Errorf("audit log: %s", log)
	}
	if info, _ := os.Stat(audit); info.Mode().Perm()&0o077 != 0 {
		t.Errorf("audit log is readable by others: %v", info.Mode())
	}
	if err := Admin([]string{"-addr", pages, "stats"}, "", io.Discard); err == nil {
		t.Error("no error with nothing running")
	}
}

func TestStartErrors(t *testing.T) {
	ctx := context.Background()
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	_, port, _ := net.SplitHostPort(busy.Addr().String())
	server := []string{"--ftp", "h:21", "--listen", "127.0.0.1:0"}
	client := []string{"--server", "h:1", "--local-port", port}
	with := func(base []string, more ...string) []string { return append(append([]string{}, base...), more...) }
	for name, args := range map[string][]string{
		"flag":    {"--nope"},
		"stray":   with(server, "stray"),
		"config":  {"--ftp", "nonsense"},
		"logfile": with(server, "--log-file", "/no/such/dir/x"),
		"audit":   with(server, "--access-log", "/no/such/dir/x"),
		"tls":     with(server, "--tls", "true", "--tls-cert", "/none", "--tls-key", "/none"),
		"listen":  {"--ftp", "h:21", "--listen", busy.Addr().String()},
		"pages":   with(server, "--status-listen", busy.Addr().String()),
	} {
		if Server(ctx, args, nil) == nil {
			t.Errorf("server %s: no error", name)
		}
	}
	for name, args := range map[string][]string{
		"config": nil,
		"listen": client,
		"pages":  with(client, "--status-listen", busy.Addr().String()),
		"tls":    with(client, "--tls", "true", "--config", "/none"),
	} {
		if Client(ctx, args, "", nil) == nil {
			t.Errorf("client %s: no error", name)
		}
	}
	bad := filepath.Join(t.TempDir(), "c.yaml")
	write(t, bad, "client: {tunnel_addr: 'h:1'}\ntls: {enabled: true, ca_file: /none}")
	if Client(ctx, []string{"--config", bad}, "", nil) == nil {
		t.Error("missing ca file: no error")
	}

	if HashPassword(strings.NewReader("\n"), io.Discard, io.Discard) == nil {
		t.Error("empty password hashed")
	}
	if HashPassword(strings.NewReader(strings.Repeat("a", 100)+"\n"), io.Discard, io.Discard) == nil {
		t.Error("over-long password hashed")
	}
	for _, args := range [][]string{{"-nope"}, {"-cert", "/no/such/dir/c"}, {"-key", "/no/such/dir/k", "-cert", filepath.Join(t.TempDir(), "c")}} {
		if Certificate(args, io.Discard) == nil {
			t.Errorf("%v: no error", args)
		}
	}
	if Admin([]string{"-nope"}, "", io.Discard) == nil || Admin([]string{"-addr", "bad host", "stats"}, "", io.Discard) == nil {
		t.Error("admin: no error")
	}
}
