package config

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/njangra/falcon-tunnel/internal/auth"
)

func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExampleConfigIsValid(t *testing.T) {
	const path = "../../config.example.yaml"
	for _, build := range []func(string, Overrides) (*Config, error){BuildServer, BuildClient} {
		if _, err := build(path, Overrides{}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEachSideNeedsOnlyItsOwnSettings(t *testing.T) {
	hash, err := auth.HashPassword("pw")
	if err != nil {
		t.Fatal(err)
	}
	server := write(t, "server: {ftp_server_addr: 'h:21'}\nauth: {enabled: true, password_hash: '"+hash+"'}")
	if _, err := BuildServer(server, Overrides{}); err != nil {
		t.Fatalf("server: %v", err)
	}
	client := write(t, "client: {tunnel_addr: 'h:8080', password: pw}\nauth: {enabled: true}\ntls: {enabled: true}")
	if _, err := BuildClient(client, Overrides{}); err != nil {
		t.Fatalf("client: %v", err)
	}
}

func TestBadSettingsAreRefused(t *testing.T) {
	for yaml, want := range map[string]string{
		"server: {ftp_server_adr: 'h:21'}":                                              "not found",
		"server: {ftp_server_addr: 'h'}":                                                "host:port",
		"server: {ftp_server_addr: 'h:99999'}":                                          "bad port",
		"server: {ftp_server_addr: 'h:21', listen_addr: ''}":                            "listen_addr",
		"server: {ftp_server_addr: 'h:21', timeout: 0s}":                                "timeout",
		"server: {ftp_server_addr: 'h:21', shutdown_timeout: -1s}":                      "shutdown_timeout",
		"server: {ftp_server_addr: 'h:21'}\nlog: {level: loud}":                         "log.level",
		"server: {ftp_server_addr: 'h:21'}\nlog: {format: xml}":                         "log.format",
		"server: {ftp_server_addr: 'h:21'}\nauth: {enabled: true, password_hash: nope}": "bcrypt",
		"server: [": "yaml",
	} {
		if _, err := BuildServer(write(t, yaml), Overrides{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", yaml, err, want)
		}
	}
	if _, err := BuildClient(write(t, "client: {tunnel_addr: 'h:1', local_ftp_port: 70000}"), Overrides{}); err == nil {
		t.Error("port 70000 accepted")
	}
	if _, err := BuildServer("/no/such/file", Overrides{}); err == nil {
		t.Error("missing file accepted")
	}
	if _, err := LoadFile("/no/such/file"); err == nil {
		t.Error("missing file loaded")
	}
}

func TestExplicitZeroIsKept(t *testing.T) {
	cfg, err := BuildClient(write(t, "client: {tunnel_addr: 'h:1', keepalive: 0s, shutdown_timeout: 0s}"), Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Client.KeepAlive != 0 || cfg.Client.ShutdownTimeout != 0 || cfg.Client.Timeout != 30*time.Second {
		t.Fatalf("got %+v", cfg.Client)
	}
}

func TestEveryFlag(t *testing.T) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	flags := RegisterFlags(fs)
	args := strings.Fields("--config c --listen :1 --ftp h:21 --max-conns 2 --server-timeout 3s " +
		"--server-idle-timeout 4s --ftp-pool-size 5 --server h:6 --local-port 7 --client-timeout 8s " +
		"--client-password p --client-idle-timeout 9s --client-keepalive 0s --client-retries 1 " +
		"--client-backoff-initial 1s --client-backoff-max 2s --password-hash x --tls-cert c --tls-key k " +
		"--shutdown-timeout 11s --log-level warn --log-file f --log-format json --auth=false --tls true")
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	cfg := Default()
	if err := ApplyOverrides(&cfg, OverridesFromFlags(flags)); err != nil {
		t.Fatal(err)
	}
	if !cfg.TLS.Enabled || cfg.Server.MaxConnections != 2 || cfg.Client.ShutdownTimeout != 11*time.Second ||
		cfg.Server.ShutdownTimeout != 11*time.Second || cfg.Log.Format != "json" {
		t.Fatalf("got %+v", cfg)
	}
	fs.VisitAll(func(f *flag.Flag) { _ = f.Value.String() })
	for _, bad := range []string{"--max-conns=2x", "--server-timeout=soon", "--tls=maybe"} {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		fs.SetOutput(new(strings.Builder))
		RegisterFlags(fs)
		if fs.Parse([]string{bad}) == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestPinningAndCertificateFiles(t *testing.T) {
	cert, key, err := GenerateSelfSigned("localhost, 127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	path := write(t, string(cert))
	until, err := CertExpiry(path)
	if err != nil || time.Until(until) > time.Hour || time.Until(until) < 59*time.Minute {
		t.Fatalf("expiry %v (%v)", until, err)
	}
	for _, bad := range []string{"/no/such/file", write(t, "junk"), write(t, string(key))} {
		if _, err := CertExpiry(bad); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}

	der := certDER(t, cert)
	sum := sha256.Sum256(der)
	cfg, err := ClientTLSConfig(TLSConfig{Enabled: true, CAFile: path, CertFingerprint: hex.EncodeToString(sum[:])})
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.VerifyPeerCertificate([][]byte{der}, nil); err != nil {
		t.Fatalf("right certificate: %v", err)
	}
	if cfg.VerifyPeerCertificate([][]byte{[]byte("other")}, nil) == nil || cfg.VerifyPeerCertificate(nil, nil) == nil {
		t.Fatal("wrong certificate accepted")
	}

	for _, bad := range []TLSConfig{
		{Enabled: true, CAFile: "/no/such/file"},
		{Enabled: true, CAFile: write(t, "junk")},
		{Enabled: true, CertFingerprint: "zz"},
		{Enabled: true, CertFingerprint: "abcd"},
	} {
		if _, err := ClientTLSConfig(bad); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	for _, bad := range []TLSConfig{{Enabled: true}, {Enabled: true, CertFile: "a", KeyFile: "b"}} {
		if _, err := ServerTLSConfig(bad); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	for _, off := range []func(TLSConfig) (any, error){
		func(c TLSConfig) (any, error) { r, err := ClientTLSConfig(c); return r == nil, err },
		func(c TLSConfig) (any, error) { r, err := ServerTLSConfig(c); return r == nil, err },
	} {
		if isNil, err := off(TLSConfig{}); err != nil || isNil != true {
			t.Error("TLS off should give no settings")
		}
	}
}

func TestFeatureSettings(t *testing.T) {
	hash, _ := auth.HashPassword("pw")
	base := "server: {ftp_server_addr: 'h:21'}\n"
	for extra, ok := range map[string]bool{
		"access: {allow: ['10.0.0.0/8'], deny: ['::1']}":                             true,
		"access: {deny: [nonsense]}":                                                 false,
		"limits: {bytes_per_second: -1}":                                             false,
		"client: {compression: 10}":                                                  false,
		"status: {listen_addr: '127.0.0.1:1', dashboard: true}":                      false,
		"status: {listen_addr: '127.0.0.1:1', dashboard: true, password_hash: nope}": false,
		"status: {listen_addr: '0.0.0.0:1', password_hash: '" + hash + "'}":          false,
		"status: {listen_addr: 'localhost:1', password_hash: '" + hash + "'}":        true,
		"status: {listen_addr: nonsense}":                                            false,
		"status: {log_interval: -1s}":                                                false,
		"client: {heartbeat: 2h}":                                                    false,
	} {
		if _, err := BuildServer(write(t, base+extra), Overrides{}); (err == nil) != ok {
			t.Errorf("%s: %v", extra, err)
		}
	}
	cfg, err := BuildServer(write(t, base), Overrides{})
	if err != nil || cfg.Limits.LoginFailuresPerMinute != 10 {
		t.Fatal("login limit is on by default", err)
	}

	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	flags := RegisterFlags(fs)
	if err := fs.Parse(strings.Fields("--allow-ips 1.1.1.1,2.2.2.2 --deny-ips= --conn-limit 1 --login-limit 2 --bandwidth 3 " +
		"--transfer-bandwidth 4 --compression 5 --dashboard true --admin-password-hash h --access-log a " +
		"--ftp-spares 6 --client-heartbeat 7s --status-listen s --stats-interval 8s")); err != nil {
		t.Fatal(err)
	}
	c := Default()
	if err := ApplyOverrides(&c, OverridesFromFlags(flags)); err != nil {
		t.Fatal(err)
	}
	if len(c.Access.Allow) != 2 || c.Access.Deny != nil || c.Limits.BytesPerSecondPerTransfer != 4 ||
		c.Client.Compression != 5 || !c.Status.Dashboard || c.Log.AccessFile != "a" || c.Server.SpareConnections != 6 ||
		c.Client.Heartbeat != 7*time.Second || c.Status.LogInterval != 8*time.Second {
		t.Fatalf("got %+v", c)
	}
}
