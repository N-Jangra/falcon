package config

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/njangra/falcon-tunnel/internal/auth"
	"github.com/njangra/falcon-tunnel/internal/guard"
	"github.com/sirupsen/logrus"
	"golang.org/x/crypto/bcrypt"
	"gopkg.in/yaml.v3"
)

// Config is the root application configuration structure.
type Config struct {
	Server ServerConfig `yaml:"server"`
	Client ClientConfig `yaml:"client"`
	Auth   AuthConfig   `yaml:"auth"`
	TLS    TLSConfig    `yaml:"tls"`
	Log    LogConfig    `yaml:"log"`
	Status StatusConfig `yaml:"status"`
	Access AccessConfig `yaml:"access"`
	Limits LimitsConfig `yaml:"limits"`
}

type ServerConfig struct {
	ListenAddr       string        `yaml:"listen_addr"`
	FTPServerAddr    string        `yaml:"ftp_server_addr"`
	MaxConnections   int           `yaml:"max_connections"`
	Timeout          time.Duration `yaml:"timeout"`
	IdleTimeout      time.Duration `yaml:"idle_timeout"`
	PoolSize         int           `yaml:"pool_size"`
	ShutdownTimeout  time.Duration `yaml:"shutdown_timeout"`  // wait for transfers on exit
	SpareConnections int           `yaml:"spare_connections"` // ftp connections opened in advance
}

type ClientConfig struct {
	TunnelAddr      string        `yaml:"tunnel_addr"`
	LocalFTPPort    int           `yaml:"local_ftp_port"`
	ListenHost      string        `yaml:"listen_host"` // default 127.0.0.1
	Timeout         time.Duration `yaml:"timeout"`
	Password        string        `yaml:"password"` // plaintext password to send when auth is enabled
	IdleTimeout     time.Duration `yaml:"idle_timeout"`
	KeepAlive       time.Duration `yaml:"keepalive"`
	MaxRetries      int           `yaml:"max_retries"`
	BackoffInitial  time.Duration `yaml:"backoff_initial"`
	BackoffMax      time.Duration `yaml:"backoff_max"`
	ShutdownTimeout time.Duration `yaml:"shutdown_timeout"` // wait for transfers on exit
	Heartbeat       time.Duration `yaml:"heartbeat"`        // on command connections; 0 is off
	Compression     int           `yaml:"compression"`      // gzip level 1-9 for transfers, 0 is off
}

// StatusConfig is for health checks and statistics, on either program.
type StatusConfig struct {
	ListenAddr   string        `yaml:"listen_addr"`   // empty: no status pages
	LogInterval  time.Duration `yaml:"log_interval"`  // 0: no periodic summary
	Dashboard    bool          `yaml:"dashboard"`     // web page at /
	PasswordHash string        `yaml:"password_hash"` // for the pages and admin actions
}

// AccessConfig says which addresses may connect.
type AccessConfig struct {
	Allow []string `yaml:"allow"`
	Deny  []string `yaml:"deny"`
}

// LimitsConfig caps rates. 0 means no limit.
type LimitsConfig struct {
	ConnectionsPerMinute      int   `yaml:"connections_per_minute"`
	LoginFailuresPerMinute    int   `yaml:"login_failures_per_minute"`
	BytesPerSecond            int64 `yaml:"bytes_per_second"`
	BytesPerSecondPerTransfer int64 `yaml:"bytes_per_second_per_transfer"`
}

type AuthConfig struct {
	Enabled      bool   `yaml:"enabled"`
	PasswordHash string `yaml:"password_hash"`
}

type TLSConfig struct {
	Enabled            bool   `yaml:"enabled"`
	CertFile           string `yaml:"cert_file"`
	KeyFile            string `yaml:"key_file"`
	CAFile             string `yaml:"ca_file"`
	ServerName         string `yaml:"server_name"`
	InsecureSkipVerify bool   `yaml:"insecure_skip_verify"`
	CertFingerprint    string `yaml:"cert_fingerprint"` // optional SHA-256 hex for pinning
}

type LogConfig struct {
	Level      string `yaml:"level"`
	FilePath   string `yaml:"file_path"`
	Format     string `yaml:"format"`      // text or json
	AccessFile string `yaml:"access_file"` // audit log, one JSON object a line
}

// Load parses YAML bytes into Config.
func Load(data []byte) (*Config, error) {
	var cfg Config
	if err := decode(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// decode reads YAML over cfg, refusing keys it does not know.
func decode(data []byte, cfg *Config) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// LoadFile reads YAML configuration from a file path.
func LoadFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Load(data)
}

// Default returns a Config populated with reasonable defaults.
func Default() Config {
	return Config{
		Server: ServerConfig{
			ListenAddr:      ":8080",
			MaxConnections:  250,
			Timeout:         30 * time.Second,
			IdleTimeout:     60 * time.Second,
			PoolSize:        100,
			ShutdownTimeout: 10 * time.Second,
		},
		Client: ClientConfig{
			LocalFTPPort:    2121,
			Heartbeat:       30 * time.Second,
			Timeout:         30 * time.Second,
			IdleTimeout:     60 * time.Second,
			KeepAlive:       30 * time.Second,
			MaxRetries:      3,
			BackoffInitial:  500 * time.Millisecond,
			BackoffMax:      5 * time.Second,
			ShutdownTimeout: 10 * time.Second,
		},
		Auth: AuthConfig{
			Enabled:      false,
			PasswordHash: "",
		},
		Limits: LimitsConfig{LoginFailuresPerMinute: 10},
		TLS: TLSConfig{
			Enabled: false,
		},
		Log: LogConfig{
			Level:  "info",
			Format: "text",
		},
	}
}

// ApplyDefaults sets defaults on a Config in-place where values are zero.
func ApplyDefaults(cfg *Config) {
	defaults := Default()

	if cfg.Server.ListenAddr == "" {
		cfg.Server.ListenAddr = defaults.Server.ListenAddr
	}
	if cfg.Server.MaxConnections == 0 {
		cfg.Server.MaxConnections = defaults.Server.MaxConnections
	}
	if cfg.Server.Timeout == 0 {
		cfg.Server.Timeout = defaults.Server.Timeout
	}
	if cfg.Server.IdleTimeout == 0 {
		cfg.Server.IdleTimeout = defaults.Server.IdleTimeout
	}
	if cfg.Server.PoolSize == 0 {
		cfg.Server.PoolSize = defaults.Server.PoolSize
	}

	if cfg.Client.LocalFTPPort == 0 {
		cfg.Client.LocalFTPPort = defaults.Client.LocalFTPPort
	}
	if cfg.Client.Timeout == 0 {
		cfg.Client.Timeout = defaults.Client.Timeout
	}
	if cfg.Client.IdleTimeout == 0 {
		cfg.Client.IdleTimeout = defaults.Client.IdleTimeout
	}
	if cfg.Client.KeepAlive == 0 {
		cfg.Client.KeepAlive = defaults.Client.KeepAlive
	}
	if cfg.Client.MaxRetries == 0 {
		cfg.Client.MaxRetries = defaults.Client.MaxRetries
	}
	if cfg.Client.BackoffInitial == 0 {
		cfg.Client.BackoffInitial = defaults.Client.BackoffInitial
	}
	if cfg.Client.BackoffMax == 0 {
		cfg.Client.BackoffMax = defaults.Client.BackoffMax
	}

	if cfg.Log.Level == "" {
		cfg.Log.Level = defaults.Log.Level
	}
	if cfg.Log.Format == "" {
		cfg.Log.Format = defaults.Log.Format
	}
}

// Validation errors for required fields.
var (
	ErrMissingServerListenAddr = errors.New("server.listen_addr is required")
	ErrMissingFTPServerAddr    = errors.New("server.ftp_server_addr is required")
	ErrMissingTunnelAddr       = errors.New("client.tunnel_addr is required")
	ErrMissingLocalFTPPort     = errors.New("client.local_ftp_port must be > 0")
	ErrMissingClientPassword   = errors.New("client.password is required when auth is enabled")
	ErrMissingPasswordHash     = errors.New("auth.password_hash is required when auth is enabled")
	ErrMissingTLSCert          = errors.New("tls.cert_file is required when TLS is enabled")
	ErrMissingTLSKey           = errors.New("tls.key_file is required when TLS is enabled")
	ErrInvalidMaxConnections   = errors.New("server.max_connections must be > 0")
	ErrInvalidTimeout          = errors.New("timeout must be > 0")
	ErrInvalidIdleTimeout      = errors.New("idle timeout must be > 0")
	ErrInvalidPoolSize         = errors.New("pool size must be > 0")
	ErrInvalidRetries          = errors.New("max retries must be >= 0")
)

// ValidateServer checks only what the tunnel server needs.
func ValidateServer(cfg *Config) error {
	c := *cfg
	// Fill in the other side so that its absence is not an error.
	c.Client.TunnelAddr, c.Client.Password = "unused:1", "unused"
	if err := Validate(&c); err != nil {
		return err
	}
	if c.Auth.Enabled {
		if _, err := bcrypt.Cost([]byte(c.Auth.PasswordHash)); err != nil {
			return fmt.Errorf("auth.password_hash is not a bcrypt hash: %w", err)
		}
	}
	return nil
}

// ValidateClient checks only what the tunnel client needs.
func ValidateClient(cfg *Config) error {
	c := *cfg
	c.Server.FTPServerAddr, c.Auth.PasswordHash = "unused:1", "unused"
	// The certificate and key stay on the server.
	c.TLS.CertFile, c.TLS.KeyFile = "unused", "unused"
	return Validate(&c)
}

// Validate checks required and minimal values.
func Validate(cfg *Config) error {
	if cfg.Server.ListenAddr == "" {
		return ErrMissingServerListenAddr
	}
	if cfg.Server.FTPServerAddr == "" {
		return ErrMissingFTPServerAddr
	}
	if cfg.Server.MaxConnections <= 0 {
		return ErrInvalidMaxConnections
	}
	if cfg.Server.Timeout <= 0 {
		return ErrInvalidTimeout
	}
	if cfg.Server.IdleTimeout <= 0 {
		return ErrInvalidIdleTimeout
	}
	if cfg.Server.PoolSize <= 0 {
		return ErrInvalidPoolSize
	}
	if cfg.Client.TunnelAddr == "" {
		return ErrMissingTunnelAddr
	}
	if cfg.Client.LocalFTPPort <= 0 {
		return ErrMissingLocalFTPPort
	}
	if cfg.Client.Timeout <= 0 {
		return ErrInvalidTimeout
	}
	if cfg.Client.IdleTimeout <= 0 {
		return ErrInvalidIdleTimeout
	}
	if cfg.Client.KeepAlive < 0 {
		return fmt.Errorf("keepalive must be >= 0")
	}
	if cfg.Client.MaxRetries < 0 {
		return ErrInvalidRetries
	}
	if cfg.Auth.Enabled && cfg.Auth.PasswordHash == "" {
		return ErrMissingPasswordHash
	}
	if cfg.Auth.Enabled && cfg.Client.Password == "" {
		return ErrMissingClientPassword
	}
	if cfg.TLS.Enabled {
		if cfg.TLS.CertFile == "" {
			return ErrMissingTLSCert
		}
		if cfg.TLS.KeyFile == "" {
			return ErrMissingTLSKey
		}
	}
	return validateValues(cfg)
}

// validateValues checks the form of settings that are present.
func validateValues(cfg *Config) error {
	for name, addr := range map[string]string{
		"server.listen_addr":     cfg.Server.ListenAddr,
		"server.ftp_server_addr": cfg.Server.FTPServerAddr,
		"client.tunnel_addr":     cfg.Client.TunnelAddr,
	} {
		_, port, err := net.SplitHostPort(addr)
		if err != nil {
			return fmt.Errorf("%s must be host:port: %w", name, err)
		}
		if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
			return fmt.Errorf("%s has a bad port %q", name, port)
		}
	}
	if cfg.Client.LocalFTPPort > 65535 {
		return fmt.Errorf("client.local_ftp_port must be at most 65535")
	}
	if cfg.Status.ListenAddr != "" {
		if _, _, err := net.SplitHostPort(cfg.Status.ListenAddr); err != nil {
			return fmt.Errorf("status.listen_addr must be host:port: %w", err)
		}
	}
	if cfg.Status.LogInterval < 0 || cfg.Client.Heartbeat < 0 || cfg.Server.SpareConnections < 0 {
		return fmt.Errorf("status.log_interval, heartbeat and spare_connections must be >= 0")
	}
	if cfg.Client.Heartbeat > time.Hour {
		return fmt.Errorf("client.heartbeat must be at most 1h")
	}
	for name, list := range map[string][]string{"access.allow": cfg.Access.Allow, "access.deny": cfg.Access.Deny} {
		if _, err := guard.ParsePrefixes(list); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	l := cfg.Limits
	if l.ConnectionsPerMinute < 0 || l.LoginFailuresPerMinute < 0 || l.BytesPerSecond < 0 || l.BytesPerSecondPerTransfer < 0 {
		return fmt.Errorf("limits must be >= 0")
	}
	if c := cfg.Client.Compression; c < 0 || c > 9 {
		return fmt.Errorf("client.compression must be 0 to 9")
	}
	if cfg.Status.Dashboard && (cfg.Status.PasswordHash == "" || cfg.Status.ListenAddr == "") {
		return fmt.Errorf("status.dashboard needs status.listen_addr and status.password_hash")
	}
	if cfg.Status.PasswordHash != "" {
		if _, err := bcrypt.Cost([]byte(cfg.Status.PasswordHash)); err != nil {
			return fmt.Errorf("status.password_hash is not a bcrypt hash: %w", err)
		}
		// The password would cross the network unencrypted otherwise.
		host, _, _ := net.SplitHostPort(cfg.Status.ListenAddr)
		if ip := net.ParseIP(host); cfg.Status.ListenAddr != "" && host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return fmt.Errorf("status.listen_addr must be a loopback address when a password is set; reach it through ssh")
		}
	}
	if cfg.Server.ShutdownTimeout < 0 || cfg.Client.ShutdownTimeout < 0 {
		return fmt.Errorf("shutdown_timeout must be >= 0")
	}
	if cfg.Log.Level != "" {
		if _, err := logrus.ParseLevel(cfg.Log.Level); err != nil {
			return fmt.Errorf("log.level: %w", err)
		}
	}
	switch cfg.Log.Format {
	case "", "text", "json":
	default:
		return fmt.Errorf("log.format must be text or json, not %q", cfg.Log.Format)
	}
	return nil
}

// Overrides hold optional CLI-provided overrides.
type Overrides struct {
	ConfigPath           *string
	ListenAddr           *string
	FTPServerAddr        *string
	MaxConnections       *int
	ServerTimeout        *time.Duration
	ServerIdle           *time.Duration
	PoolSize             *int
	TunnelAddr           *string
	LocalFTPPort         *int
	ClientTimeout        *time.Duration
	ClientPassword       *string
	ClientIdle           *time.Duration
	ClientKeepAlive      *time.Duration
	ClientRetries        *int
	ClientBackoffInitial *time.Duration
	ClientBackoffMax     *time.Duration
	AuthEnabled          *bool
	Password             *string
	PasswordHash         *string
	TLSEnabled           *bool
	TLSCertFile          *string
	TLSKeyFile           *string
	AllowIPs             *string
	DenyIPs              *string
	ConnLimit            *int
	LoginLimit           *int
	Bandwidth            *int
	TransferBandwidth    *int
	Compression          *int
	Dashboard            *bool
	AdminHash            *string
	AccessLog            *string
	ShutdownTimeout      *time.Duration
	SpareConnections     *int
	Heartbeat            *time.Duration
	StatusAddr           *string
	StatsInterval        *time.Duration
	LogLevel             *string
	LogFilePath          *string
	LogFormat            *string
}

// ApplyOverrides mutates cfg using non-nil override values.
func ApplyOverrides(cfg *Config, o Overrides) error {
	if o.ListenAddr != nil {
		cfg.Server.ListenAddr = *o.ListenAddr
	}
	if o.FTPServerAddr != nil {
		cfg.Server.FTPServerAddr = *o.FTPServerAddr
	}
	if o.MaxConnections != nil {
		cfg.Server.MaxConnections = *o.MaxConnections
	}
	if o.ServerTimeout != nil {
		cfg.Server.Timeout = *o.ServerTimeout
	}
	if o.ServerIdle != nil {
		cfg.Server.IdleTimeout = *o.ServerIdle
	}
	if o.PoolSize != nil {
		cfg.Server.PoolSize = *o.PoolSize
	}
	if o.TunnelAddr != nil {
		cfg.Client.TunnelAddr = *o.TunnelAddr
	}
	if o.LocalFTPPort != nil {
		cfg.Client.LocalFTPPort = *o.LocalFTPPort
	}
	if o.ClientTimeout != nil {
		cfg.Client.Timeout = *o.ClientTimeout
	}
	if o.ClientPassword != nil {
		cfg.Client.Password = *o.ClientPassword
	}
	if o.ClientIdle != nil {
		cfg.Client.IdleTimeout = *o.ClientIdle
	}
	if o.ClientKeepAlive != nil {
		cfg.Client.KeepAlive = *o.ClientKeepAlive
	}
	if o.ClientRetries != nil {
		cfg.Client.MaxRetries = *o.ClientRetries
	}
	if o.ClientBackoffInitial != nil {
		cfg.Client.BackoffInitial = *o.ClientBackoffInitial
	}
	if o.ClientBackoffMax != nil {
		cfg.Client.BackoffMax = *o.ClientBackoffMax
	}
	if o.AuthEnabled != nil {
		cfg.Auth.Enabled = *o.AuthEnabled
	}
	if o.PasswordHash != nil {
		cfg.Auth.PasswordHash = *o.PasswordHash
	}
	if o.Password != nil {
		hash, err := auth.HashPassword(*o.Password)
		if err != nil {
			return fmt.Errorf("hash password: %w", err)
		}
		cfg.Auth.PasswordHash = hash
	}
	if o.TLSEnabled != nil {
		cfg.TLS.Enabled = *o.TLSEnabled
	}
	if o.TLSCertFile != nil {
		cfg.TLS.CertFile = *o.TLSCertFile
	}
	if o.TLSKeyFile != nil {
		cfg.TLS.KeyFile = *o.TLSKeyFile
	}
	if o.ShutdownTimeout != nil {
		cfg.Server.ShutdownTimeout = *o.ShutdownTimeout
		cfg.Client.ShutdownTimeout = *o.ShutdownTimeout
	}
	if o.SpareConnections != nil {
		cfg.Server.SpareConnections = *o.SpareConnections
	}
	if o.Heartbeat != nil {
		cfg.Client.Heartbeat = *o.Heartbeat
	}
	if o.StatusAddr != nil {
		cfg.Status.ListenAddr = *o.StatusAddr
	}
	if o.StatsInterval != nil {
		cfg.Status.LogInterval = *o.StatsInterval
	}
	if o.AllowIPs != nil {
		cfg.Access.Allow = splitList(*o.AllowIPs)
	}
	if o.DenyIPs != nil {
		cfg.Access.Deny = splitList(*o.DenyIPs)
	}
	if o.ConnLimit != nil {
		cfg.Limits.ConnectionsPerMinute = *o.ConnLimit
	}
	if o.LoginLimit != nil {
		cfg.Limits.LoginFailuresPerMinute = *o.LoginLimit
	}
	if o.Bandwidth != nil {
		cfg.Limits.BytesPerSecond = int64(*o.Bandwidth)
	}
	if o.TransferBandwidth != nil {
		cfg.Limits.BytesPerSecondPerTransfer = int64(*o.TransferBandwidth)
	}
	if o.Compression != nil {
		cfg.Client.Compression = *o.Compression
	}
	if o.Dashboard != nil {
		cfg.Status.Dashboard = *o.Dashboard
	}
	if o.AdminHash != nil {
		cfg.Status.PasswordHash = *o.AdminHash
	}
	if o.AccessLog != nil {
		cfg.Log.AccessFile = *o.AccessLog
	}
	if o.LogLevel != nil {
		cfg.Log.Level = *o.LogLevel
	}
	if o.LogFilePath != nil {
		cfg.Log.FilePath = *o.LogFilePath
	}
	if o.LogFormat != nil {
		cfg.Log.Format = *o.LogFormat
	}
	return nil
}

// splitList reads a comma-separated flag; empty gives no entries.
func splitList(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

// Flag wrappers to track whether a flag was set.
type stringFlag struct {
	value string
	set   bool
}

func (f *stringFlag) String() string { return f.value }
func (f *stringFlag) Set(v string) error {
	f.value = v
	f.set = true
	return nil
}

type intFlag struct {
	value int
	set   bool
}

func (f *intFlag) String() string { return fmt.Sprintf("%d", f.value) }
func (f *intFlag) Set(v string) error {
	parsed, err := strconv.Atoi(v)
	if err != nil {
		return err
	}
	f.value = parsed
	f.set = true
	return nil
}

type durationFlag struct {
	value time.Duration
	set   bool
}

func (f *durationFlag) String() string { return f.value.String() }
func (f *durationFlag) Set(v string) error {
	d, err := time.ParseDuration(v)
	if err != nil {
		return err
	}
	f.value = d
	f.set = true
	return nil
}

type boolFlag struct {
	value bool
	set   bool
}

func (f *boolFlag) String() string { return fmt.Sprintf("%t", f.value) }
func (f *boolFlag) Set(v string) error {
	if v == "" {
		f.value = true
		f.set = true
		return nil
	}
	switch v {
	case "true", "1":
		f.value = true
	case "false", "0":
		f.value = false
	default:
		return fmt.Errorf("invalid bool %q", v)
	}
	f.set = true
	return nil
}

// CLIFlags holds registered flag pointers for reuse in both binaries.
type CLIFlags struct {
	ConfigPath stringFlag

	ListenAddr     stringFlag
	FTPServerAddr  stringFlag
	MaxConnections intFlag
	ServerTimeout  durationFlag
	ServerIdle     durationFlag
	PoolSize       intFlag

	TunnelAddr           stringFlag
	LocalFTPPort         intFlag
	ClientTimeout        durationFlag
	ClientPassword       stringFlag
	ClientIdle           durationFlag
	ClientKeepAlive      durationFlag
	ClientRetries        intFlag
	ClientBackoffInitial durationFlag
	ClientBackoffMax     durationFlag

	AuthEnabled  boolFlag
	Password     stringFlag
	PasswordHash stringFlag

	TLSEnabled  boolFlag
	TLSCertFile stringFlag
	TLSKeyFile  stringFlag

	AllowIPs          stringFlag
	DenyIPs           stringFlag
	ConnLimit         intFlag
	LoginLimit        intFlag
	Bandwidth         intFlag
	TransferBandwidth intFlag
	Compression       intFlag
	Dashboard         boolFlag
	AdminHash         stringFlag
	AccessLog         stringFlag

	ShutdownTimeout durationFlag

	SpareConnections intFlag
	Heartbeat        durationFlag
	StatusAddr       stringFlag
	StatsInterval    durationFlag

	LogLevel    stringFlag
	LogFilePath stringFlag
	LogFormat   stringFlag
}

// RegisterFlags binds CLI flags on the provided FlagSet.
func RegisterFlags(fs *flag.FlagSet) *CLIFlags {
	flags := &CLIFlags{}

	fs.Var(&flags.ConfigPath, "config", "Path to YAML configuration file")

	fs.Var(&flags.ListenAddr, "listen", "Server listen address (e.g. :8080)")
	fs.Var(&flags.FTPServerAddr, "ftp", "Target FTP server address (host:port)")
	fs.Var(&flags.MaxConnections, "max-conns", "Maximum concurrent connections")
	fs.Var(&flags.ServerTimeout, "server-timeout", "Server timeout (e.g. 30s)")
	fs.Var(&flags.ServerIdle, "server-idle-timeout", "Idle timeout for server-side connections (e.g. 60s)")
	fs.Var(&flags.PoolSize, "ftp-pool-size", "FTP connection pool size")

	fs.Var(&flags.TunnelAddr, "server", "Tunnel server address (host:port)")
	fs.Var(&flags.LocalFTPPort, "local-port", "Local FTP port to listen on")
	fs.Var(&flags.ClientTimeout, "client-timeout", "Client timeout (e.g. 30s)")
	fs.Var(&flags.ClientPassword, "client-password", "Plaintext password for client authentication")
	fs.Var(&flags.ClientIdle, "client-idle-timeout", "Idle timeout for client-side connections (e.g. 60s)")
	fs.Var(&flags.ClientKeepAlive, "client-keepalive", "TCP keepalive interval (0 to disable)")
	fs.Var(&flags.ClientRetries, "client-retries", "Max retries for connecting to tunnel server")
	fs.Var(&flags.ClientBackoffInitial, "client-backoff-initial", "Initial backoff for reconnect (e.g. 500ms)")
	fs.Var(&flags.ClientBackoffMax, "client-backoff-max", "Max backoff for reconnect (e.g. 5s)")

	fs.Var(&flags.AuthEnabled, "auth", "Enable authentication (true/false)")
	fs.Var(&flags.Password, "password", "Plaintext password (hashed internally)")
	fs.Var(&flags.PasswordHash, "password-hash", "Existing bcrypt password hash")

	fs.Var(&flags.TLSEnabled, "tls", "Enable TLS (true/false)")
	fs.Var(&flags.TLSCertFile, "tls-cert", "TLS certificate file")
	fs.Var(&flags.TLSKeyFile, "tls-key", "TLS private key file")

	fs.Var(&flags.ShutdownTimeout, "shutdown-timeout", "How long to wait for transfers on exit (e.g. 10s)")

	fs.Var(&flags.SpareConnections, "ftp-spares", "FTP connections to keep open in advance")
	fs.Var(&flags.Heartbeat, "client-heartbeat", "Heartbeat on command connections (0 to disable)")
	fs.Var(&flags.StatusAddr, "status-listen", "Address for health and statistics pages (e.g. 127.0.0.1:9090)")
	fs.Var(&flags.StatsInterval, "stats-interval", "Log statistics this often (e.g. 1m)")

	fs.Var(&flags.AllowIPs, "allow-ips", "Addresses allowed to connect, comma separated")
	fs.Var(&flags.DenyIPs, "deny-ips", "Addresses refused, comma separated")
	fs.Var(&flags.ConnLimit, "conn-limit", "Connections a minute from one address (0: no limit)")
	fs.Var(&flags.LoginLimit, "login-limit", "Failed logins a minute from one address (0: no limit)")
	fs.Var(&flags.Bandwidth, "bandwidth", "Bytes a second for all transfers together (0: no limit)")
	fs.Var(&flags.TransferBandwidth, "transfer-bandwidth", "Bytes a second for each transfer (0: no limit)")
	fs.Var(&flags.Compression, "compression", "Gzip level for transfers, 1-9 (0: off)")
	fs.Var(&flags.Dashboard, "dashboard", "Serve the web dashboard")
	fs.Var(&flags.AdminHash, "admin-password-hash", "bcrypt hash of the admin password")
	fs.Var(&flags.AccessLog, "access-log", "Audit log file")

	fs.Var(&flags.LogLevel, "log-level", "Log level (debug, info, warn, error)")
	fs.Var(&flags.LogFilePath, "log-file", "Log file path (optional)")
	fs.Var(&flags.LogFormat, "log-format", "Log format: text or json")

	return flags
}

// OverridesFromFlags converts parsed CLIFlags into Overrides.
func OverridesFromFlags(f *CLIFlags) Overrides {
	ov := Overrides{}

	if f.ConfigPath.set {
		ov.ConfigPath = &f.ConfigPath.value
	}
	if f.ListenAddr.set {
		ov.ListenAddr = &f.ListenAddr.value
	}
	if f.FTPServerAddr.set {
		ov.FTPServerAddr = &f.FTPServerAddr.value
	}
	if f.MaxConnections.set {
		ov.MaxConnections = &f.MaxConnections.value
	}
	if f.ServerTimeout.set {
		ov.ServerTimeout = &f.ServerTimeout.value
	}
	if f.ServerIdle.set {
		ov.ServerIdle = &f.ServerIdle.value
	}
	if f.PoolSize.set {
		ov.PoolSize = &f.PoolSize.value
	}
	if f.TunnelAddr.set {
		ov.TunnelAddr = &f.TunnelAddr.value
	}
	if f.LocalFTPPort.set {
		ov.LocalFTPPort = &f.LocalFTPPort.value
	}
	if f.ClientTimeout.set {
		ov.ClientTimeout = &f.ClientTimeout.value
	}
	if f.ClientPassword.set {
		ov.ClientPassword = &f.ClientPassword.value
	}
	if f.ClientIdle.set {
		ov.ClientIdle = &f.ClientIdle.value
	}
	if f.ClientKeepAlive.set {
		ov.ClientKeepAlive = &f.ClientKeepAlive.value
	}
	if f.ClientRetries.set {
		ov.ClientRetries = &f.ClientRetries.value
	}
	if f.ClientBackoffInitial.set {
		ov.ClientBackoffInitial = &f.ClientBackoffInitial.value
	}
	if f.ClientBackoffMax.set {
		ov.ClientBackoffMax = &f.ClientBackoffMax.value
	}
	if f.AuthEnabled.set {
		ov.AuthEnabled = &f.AuthEnabled.value
	}
	if f.Password.set {
		ov.Password = &f.Password.value
	}
	if f.PasswordHash.set {
		ov.PasswordHash = &f.PasswordHash.value
	}
	if f.TLSEnabled.set {
		ov.TLSEnabled = &f.TLSEnabled.value
	}
	if f.TLSCertFile.set {
		ov.TLSCertFile = &f.TLSCertFile.value
	}
	if f.TLSKeyFile.set {
		ov.TLSKeyFile = &f.TLSKeyFile.value
	}
	if f.ShutdownTimeout.set {
		ov.ShutdownTimeout = &f.ShutdownTimeout.value
	}
	if f.SpareConnections.set {
		ov.SpareConnections = &f.SpareConnections.value
	}
	if f.Heartbeat.set {
		ov.Heartbeat = &f.Heartbeat.value
	}
	if f.StatusAddr.set {
		ov.StatusAddr = &f.StatusAddr.value
	}
	if f.StatsInterval.set {
		ov.StatsInterval = &f.StatsInterval.value
	}
	if f.AllowIPs.set {
		ov.AllowIPs = &f.AllowIPs.value
	}
	if f.DenyIPs.set {
		ov.DenyIPs = &f.DenyIPs.value
	}
	if f.ConnLimit.set {
		ov.ConnLimit = &f.ConnLimit.value
	}
	if f.LoginLimit.set {
		ov.LoginLimit = &f.LoginLimit.value
	}
	if f.Bandwidth.set {
		ov.Bandwidth = &f.Bandwidth.value
	}
	if f.TransferBandwidth.set {
		ov.TransferBandwidth = &f.TransferBandwidth.value
	}
	if f.Compression.set {
		ov.Compression = &f.Compression.value
	}
	if f.Dashboard.set {
		ov.Dashboard = &f.Dashboard.value
	}
	if f.AdminHash.set {
		ov.AdminHash = &f.AdminHash.value
	}
	if f.AccessLog.set {
		ov.AccessLog = &f.AccessLog.value
	}
	if f.LogLevel.set {
		ov.LogLevel = &f.LogLevel.value
	}
	if f.LogFilePath.set {
		ov.LogFilePath = &f.LogFilePath.value
	}
	if f.LogFormat.set {
		ov.LogFormat = &f.LogFormat.value
	}
	return ov
}

// Build constructs a Config using defaults, optional file, and overrides.
func Build(filePath string, overrides Overrides) (*Config, error) {
	return build(filePath, overrides, Validate)
}

// BuildServer is Build for the tunnel server.
func BuildServer(filePath string, overrides Overrides) (*Config, error) {
	return build(filePath, overrides, ValidateServer)
}

// BuildClient is Build for the tunnel client.
func BuildClient(filePath string, overrides Overrides) (*Config, error) {
	return build(filePath, overrides, ValidateClient)
}

func build(filePath string, overrides Overrides, validate func(*Config) error) (*Config, error) {
	cfg := Default()
	if filePath != "" {
		data, err := os.ReadFile(filePath)
		if err != nil {
			return nil, err
		}
		if err := decode(data, &cfg); err != nil {
			return nil, fmt.Errorf("%s: %w", filePath, err)
		}
	}

	if err := ApplyOverrides(&cfg, overrides); err != nil {
		return nil, err
	}
	if err := validate(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
