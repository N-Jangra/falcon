package tunnel

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/njangra/falcon-tunnel/internal/auth"
	"github.com/njangra/falcon-tunnel/internal/config"
	"github.com/sirupsen/logrus"
)

func TestPassivePort(t *testing.T) {
	for line, want := range map[string]int{
		"227 Entering Passive Mode (10,0,0,1,195,80).\r\n":   195*256 + 80,
		"229 Entering Extended Passive Mode (|||50000|)\r\n": 50000,
		"229 bad (|||70000|)\r\n":                            0,
		"230 Login successful.\r\n":                          0,
	} {
		if got, _, _ := passivePort(line); got != want {
			t.Errorf("%q: got %d, want %d", line, got, want)
		}
	}
}

// fakeFTP understands just enough to download and upload in passive mode.
func fakeFTP(ln net.Listener, stored chan<- string) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			var data net.Listener
			fmt.Fprint(conn, "220 ready\r\n")
			in := bufio.NewScanner(conn)
			for in.Scan() {
				switch verb := strings.Fields(in.Text())[0]; verb {
				case "PASV", "EPSV":
					data, err = net.Listen("tcp", "127.0.0.1:0")
					if err != nil {
						return
					}
					port := data.Addr().(*net.TCPAddr).Port
					if verb == "EPSV" {
						fmt.Fprintf(conn, "229 ok (|||%d|)\r\n", port)
					} else {
						fmt.Fprintf(conn, "227 ok (192,0,2,1,%d,%d)\r\n", port>>8, port&255)
					}
				case "RETR", "STOR":
					d, err := data.Accept()
					data.Close()
					if err != nil {
						return
					}
					fmt.Fprint(conn, "150 go\r\n")
					if verb == "RETR" {
						io.WriteString(d, strings.Repeat("x", 1<<20))
					} else {
						body, _ := io.ReadAll(d)
						stored <- string(body)
					}
					d.Close()
					fmt.Fprint(conn, "226 done\r\n")
				default:
					fmt.Fprint(conn, "200 ok\r\n")
				}
			}
		}()
	}
}

func TestFTPTransfers(t *testing.T)    { testFTPTransfers(t, false) }
func TestFTPTransfersTLS(t *testing.T) { testFTPTransfers(t, true) }

func testFTPTransfers(t *testing.T, useTLS bool) {
	listen := func() net.Listener {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		return ln
	}
	ftpLn, serverLn := listen(), listen()
	stored := make(chan string, 1)
	go fakeFTP(ftpLn, stored)

	hash, err := auth.HashPassword("secret")
	if err != nil {
		t.Fatal(err)
	}
	log := logrus.New()
	log.SetOutput(io.Discard)
	cfg := config.Config{
		Server: config.ServerConfig{FTPServerAddr: ftpLn.Addr().String(), Timeout: 2 * time.Second, IdleTimeout: 5 * time.Second, PoolSize: 5},
		Client: config.ClientConfig{TunnelAddr: serverLn.Addr().String(), LocalFTPPort: pickFreePort(t), Timeout: 2 * time.Second, IdleTimeout: 5 * time.Second, Password: "secret"},
		Auth:   config.AuthConfig{Enabled: true, PasswordHash: hash},
	}
	var clientTLS *tls.Config
	if useTLS {
		var serverTLS *tls.Config
		serverTLS, clientTLS = testTLS(t)
		serverLn = tls.NewListener(serverLn, serverTLS)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go NewServer(cfg, nil, log).Serve(ctx, serverLn)
	go NewClient(cfg, log, clientTLS).Start(ctx)

	var conn net.Conn
	for i := 0; i < 50; i++ {
		if conn, err = net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(cfg.Client.LocalFTPPort)); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(conn)
	expect := func(code string) string {
		line, err := r.ReadString('\n')
		if err != nil || !strings.HasPrefix(line, code) {
			t.Fatalf("want %s, got %q (%v)", code, line, err)
		}
		return line
	}
	send := func(cmd string) { fmt.Fprint(conn, cmd+"\r\n") }
	dataConn := func(cmd string) net.Conn {
		send(cmd)
		code := map[string]string{"PASV": "227", "EPSV": "229"}[cmd]
		port, _, ok := passivePort(expect(code))
		if !ok {
			t.Fatal("no passive port")
		}
		d, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			t.Fatal(err)
		}
		_ = d.SetDeadline(time.Now().Add(5 * time.Second))
		return d
	}

	expect("220")
	send("PORT 127,0,0,1,1,1")
	expect("502")
	send("AUTH TLS")
	expect("502")

	d := dataConn("PASV")
	send("RETR big")
	expect("150")
	body, err := io.ReadAll(d)
	if err != nil || len(body) != 1<<20 {
		t.Fatalf("download: %d bytes, %v", len(body), err)
	}
	expect("226")

	d = dataConn("EPSV")
	send("STOR up")
	expect("150")
	io.WriteString(d, "uploaded")
	d.Close()
	expect("226")
	if got := <-stored; got != "uploaded" {
		t.Fatalf("upload: %q", got)
	}
}

func TestUnannouncedPortIsRefused(t *testing.T) {
	s := NewServer(config.Config{}, nil, nil)
	if s.claim("a", 22) {
		t.Fatal("a port nobody announced was accepted")
	}
	s.allow("a", 5000)
	if s.claim("b", 5000) || !s.claim("a", 5000) || s.claim("a", 5000) {
		t.Fatal("an announced port is good exactly once")
	}
}
