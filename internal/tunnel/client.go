package tunnel

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/njangra/falcon-tunnel/internal/auth"
	"github.com/njangra/falcon-tunnel/internal/config"
	"github.com/njangra/falcon-tunnel/internal/guard"
	"github.com/njangra/falcon-tunnel/internal/stats"
	"github.com/njangra/falcon-tunnel/pkg/protocol"
	"github.com/sirupsen/logrus"
)

// Client dials a tunnel server and forwards local FTP connections through it.
type Client struct {
	cfg     config.Config
	logger  *logrus.Logger
	tlsCfg  *tls.Config
	mu      sync.Mutex
	running bool

	transfers transfers
	guard     *guard.Guard
	audit     *slog.Logger
	stats     *stats.Collector
}

// NewClient constructs a Client with defaults.
func NewClient(cfg config.Config, logger *logrus.Logger, tlsCfg *tls.Config) *Client {
	if logger == nil {
		logger = logrus.New()
	}
	rules := rulesOf(cfg)
	// Failed logins are the server's matter.
	rules.LoginFailuresPerMinute = 0
	g, err := guard.New(rules)
	if err != nil {
		logger.WithError(err).Error("bad access rules")
		g, _ = guard.New(guard.Rules{Deny: []string{"0.0.0.0/0", "::/0"}})
	}
	return &Client{
		guard:  g,
		audit:  slog.New(slog.DiscardHandler),
		cfg:    cfg,
		logger: logger,
		tlsCfg: tlsCfg,
		stats:  stats.New(),
	}
}

// SetAudit records connections. Call it before Start.
func (c *Client) SetAudit(audit *slog.Logger) { c.audit = audit }

// Reload applies the access rules and connection limit while running.
func (c *Client) Reload(cfg config.Config) error {
	rules := rulesOf(cfg)
	rules.LoginFailuresPerMinute = 0
	return c.guard.Set(rules)
}

// Stats returns the client's counters.
func (c *Client) Stats() *stats.Collector { return c.stats }

// Ready reports whether the tunnel server accepts connections.
func (c *Client) Ready(ctx context.Context) error {
	conn, err := c.dialOnce(ctx)
	if err != nil {
		c.logger.WithError(err).Warn("readiness check failed")
		return err
	}
	return conn.Close()
}

// Start begins listening on the configured local FTP port and forwarding connections.
func (c *Client) Start(ctx context.Context) error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return fmt.Errorf("client already running")
	}
	c.running = true
	c.mu.Unlock()

	host := c.cfg.Client.ListenHost
	if host == "" {
		host = "127.0.0.1" // nobody else on the network may use the tunnel
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(c.cfg.Client.LocalFTPPort)))
	if err != nil {
		return fmt.Errorf("listen local ftp: %w", err)
	}
	defer ln.Close()
	c.logger.Infof("client listening on %s", ln.Addr())

	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	// Sessions outlive ctx while their transfers finish.
	connCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()

	var wg sync.WaitGroup
	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				c.transfers.wait(c.cfg.Client.ShutdownTimeout)
				cancel()
				wg.Wait()
				return nil
			default:
				c.logger.WithError(err).Warn("accept failed")
				continue
			}
		}

		if why := c.guard.Admit(conn.RemoteAddr()); why != "" {
			c.logger.WithField("remote", conn.RemoteAddr().String()).Warn("refused: " + why)
			c.audit.Warn("refused", "remote", conn.RemoteAddr().String(), "reason", why)
			c.stats.Reject()
			_ = conn.Close()
			continue
		}

		wg.Add(1)
		go func(localConn net.Conn) {
			defer wg.Done()
			if err := c.handleLocalConn(connCtx, localConn); err != nil {
				c.logger.WithError(err).Warn("ftp session failed")
			}
		}(conn)
	}
}

// open makes a tunnel connection and says what it is for: port 0 is an FTP
// command connection, anything else the data connection for that port.
func (c *Client) open(ctx context.Context, port int) (net.Conn, error) {
	conn, err := c.dialWithRetry(ctx)
	if err != nil {
		c.stats.DialFailed()
		return nil, err
	}
	if c.cfg.Auth.Enabled {
		if err := auth.HandshakeClient(conn, c.cfg.Client.Password, c.cfg.Client.Timeout); err != nil {
			_ = conn.Close()
			c.stats.LoginFailed()
			return nil, fmt.Errorf("auth handshake: %w", err)
		}
	}
	msg := protocol.Message{Type: protocol.MsgOpen}
	if port != 0 {
		msg.Payload = []byte(strconv.Itoa(port))
		if level := c.cfg.Client.Compression; level != 0 {
			msg.Payload = fmt.Appendf(msg.Payload, " z%d", level)
		}
	}
	frame, err := protocol.Encode(msg)
	if err == nil {
		_, err = conn.Write(frame)
	}
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("send open: %w", err)
	}
	if port == 0 {
		return newClientFrames(conn, c.cfg.Client.Heartbeat), nil
	}
	if level := c.cfg.Client.Compression; level != 0 {
		z, err := newZipped(conn, level)
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		return z, nil
	}
	return conn, nil
}

func (c *Client) handleLocalConn(ctx context.Context, localConn net.Conn) (err error) {
	defer localConn.Close()

	tunnelConn, err := c.open(ctx, 0)
	if err != nil {
		_, _ = io.WriteString(localConn, "421 The tunnel is not available.\r\n")
		return err
	}
	defer tunnelConn.Close()
	defer context.AfterFunc(ctx, func() {
		_ = localConn.Close()
		_ = tunnelConn.Close()
	})()

	count := c.stats.Open(stats.Session, localConn.RemoteAddr().String())
	c.logger.WithFields(logrus.Fields{
		"id":     count.ID,
		"local":  localConn.RemoteAddr().String(),
		"server": c.cfg.Client.TunnelAddr,
	}).Info("ftp session started (client)")
	defer func() { c.logger.WithFields(count.Close(err)).Info("ftp session ended (client)") }()

	count.OnKill(func() {
		_ = localConn.Close()
		_ = tunnelConn.Close()
	})
	c.audit.Info("session started", "id", count.ID, "remote", localConn.RemoteAddr().String())
	defer c.audit.Info("session ended", "id", count.ID)

	// Both directions write to the FTP program.
	var writeMu sync.Mutex
	reply := func(b []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_, err := localConn.Write(b)
		return err
	}

	// The listener for the latest passive reply, not yet connected to.
	var pending net.Listener
	var data sync.WaitGroup
	done := make(chan error, 2)
	go func() {
		done <- eachLine(localConn, func(line []byte) error {
			// The tunnel cannot follow connections made back to this side,
			// nor read replies the FTP program encrypts itself.
			switch verb, _ := command(line); verb {
			case "PORT", "EPRT":
				return reply([]byte("502 Use passive mode through this tunnel.\r\n"))
			case "AUTH":
				return reply([]byte("502 Use plain FTP; the tunnel provides encryption.\r\n"))
			}
			_, err := tunnelConn.Write(line)
			return err
		})
	}()
	go func() {
		done <- eachLine(tunnelConn, func(line []byte) error {
			port, extended, ok := passivePort(string(line))
			if !ok {
				return reply(line)
			}
			if pending != nil {
				_ = pending.Close()
			}
			ln, err := c.listenData(ctx, localConn, port, &data)
			if err != nil {
				c.logger.WithError(err).Warn("cannot open a data connection")
				return reply([]byte("425 Cannot open a data connection.\r\n"))
			}
			pending = ln
			return reply([]byte(passiveText(ln.Addr().(*net.TCPAddr), extended)))
		})
	}()

	err = <-done
	_ = localConn.Close()
	_ = tunnelConn.Close()
	<-done
	if pending != nil {
		_ = pending.Close()
	}
	data.Wait()
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

// listenData waits, where the FTP program reached us, for its one data
// connection, and carries that to the server's port.
func (c *Client) listenData(ctx context.Context, control net.Conn, port int, wg *sync.WaitGroup) (net.Listener, error) {
	local, ok := control.LocalAddr().(*net.TCPAddr)
	peer, ok2 := control.RemoteAddr().(*net.TCPAddr)
	if !ok || !ok2 {
		return nil, errors.New("not a TCP connection")
	}
	ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: local.IP, Zone: local.Zone})
	if err != nil {
		return nil, err
	}
	if c.cfg.Client.Timeout > 0 {
		_ = ln.SetDeadline(time.Now().Add(c.cfg.Client.Timeout))
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		defer ln.Close()
		for {
			conn, err := ln.AcceptTCP()
			if err != nil {
				return
			}
			// Only the program that asked may use it.
			if !conn.RemoteAddr().(*net.TCPAddr).IP.Equal(peer.IP) {
				_ = conn.Close()
				continue
			}
			_ = ln.Close()
			defer conn.Close()
			tunnelConn, err := c.open(ctx, port)
			if err != nil {
				c.logger.WithError(err).Warn("data connection failed")
				return
			}
			defer context.AfterFunc(ctx, func() {
				_ = conn.Close()
				_ = tunnelConn.Close()
			})()
			defer c.transfers.start()()
			count := c.stats.Open(stats.Transfer, conn.RemoteAddr().String())
			count.OnKill(func() {
				_ = conn.Close()
				_ = tunnelConn.Close()
			})
			err = relay(&counted{conn, count.Up}, &counted{tunnelConn, count.Down}, c.cfg.Client.IdleTimeout)
			done := c.logger.WithFields(count.Close(err))
			if err != nil {
				done = done.WithError(err)
			}
			done.Info("transfer ended (client)")
			return
		}
	}()
	return ln, nil
}

func (c *Client) dialWithRetry(ctx context.Context) (net.Conn, error) {
	attempts := c.cfg.Client.MaxRetries
	if attempts == 0 {
		attempts = 1
	}
	backoff := c.cfg.Client.BackoffInitial
	if backoff == 0 {
		backoff = 500 * time.Millisecond
	}
	maxBackoff := c.cfg.Client.BackoffMax
	if maxBackoff == 0 {
		maxBackoff = 5 * time.Second
	}

	for i := 0; ; i++ {
		conn, err := c.dialOnce(ctx)
		if err == nil {
			return conn, nil
		}
		if i+1 >= attempts {
			return nil, fmt.Errorf("dial tunnel server: %w", err)
		}
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func (c *Client) dialOnce(ctx context.Context) (net.Conn, error) {
	dialTimeout := c.cfg.Client.Timeout
	if dialTimeout == 0 {
		dialTimeout = 30 * time.Second
	}
	keepAlive := c.cfg.Client.KeepAlive
	if keepAlive == 0 {
		keepAlive = -1 // off; zero would mean Go's own default
	}
	dialer := &net.Dialer{Timeout: dialTimeout, KeepAlive: keepAlive}
	if c.tlsCfg != nil {
		tlsDialer := tls.Dialer{
			NetDialer: dialer,
			Config:    c.tlsCfg,
		}
		return tlsDialer.DialContext(ctx, "tcp", c.cfg.Client.TunnelAddr)
	}
	return dialer.DialContext(ctx, "tcp", c.cfg.Client.TunnelAddr)
}
