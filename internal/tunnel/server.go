package tunnel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/njangra/falcon-tunnel/internal/auth"
	"github.com/njangra/falcon-tunnel/internal/config"
	"github.com/njangra/falcon-tunnel/internal/guard"
	"github.com/njangra/falcon-tunnel/internal/stats"
	"github.com/njangra/falcon-tunnel/pkg/protocol"
	"github.com/sirupsen/logrus"
)

// Server authenticates clients and carries their FTP sessions to an FTP server.
type Server struct {
	cfg           config.Config
	authenticator atomic.Pointer[auth.Authenticator]
	logger        *logrus.Logger

	conns   map[uint64]net.Conn
	connMu  sync.Mutex
	nextID  uint64
	maxConn int
	wg      sync.WaitGroup

	pool      *connPool
	transfers transfers
	stats     *stats.Collector

	announced map[announced]time.Time // guarded by connMu

	guard     *guard.Guard
	bandwidth *guard.Bucket // all transfers together
	perStream atomic.Int64  // bytes a second for each
	audit     *slog.Logger
}

// NewServer constructs a Server.
func NewServer(cfg config.Config, authenticator *auth.Authenticator, logger *logrus.Logger) *Server {
	if authenticator == nil {
		authenticator = auth.New(cfg.Auth.PasswordHash)
	}
	if logger == nil {
		logger = logrus.New()
	}
	// Rules are checked by config validation; bad ones here refuse everyone.
	g, err := guard.New(rulesOf(cfg))
	if err != nil {
		logger.WithError(err).Error("bad access rules")
		g, _ = guard.New(guard.Rules{Deny: []string{"0.0.0.0/0", "::/0"}})
	}
	pool := newConnPool(cfg.Server.FTPServerAddr, cfg.Server.Timeout, cfg.Server.IdleTimeout, cfg.Server.PoolSize, cfg.Server.SpareConnections)
	s := &Server{
		cfg:       cfg,
		guard:     g,
		bandwidth: guard.NewBucket(cfg.Limits.BytesPerSecond),
		audit:     slog.New(slog.DiscardHandler),
		logger:    logger,
		conns:     make(map[uint64]net.Conn),
		maxConn:   cfg.Server.MaxConnections,
		pool:      pool,
		stats:     stats.New(),
		announced: make(map[announced]time.Time),
	}
	s.authenticator.Store(authenticator)
	s.perStream.Store(cfg.Limits.BytesPerSecondPerTransfer)
	return s
}

func rulesOf(cfg config.Config) guard.Rules {
	return guard.Rules{
		Allow: cfg.Access.Allow, Deny: cfg.Access.Deny,
		ConnectionsPerMinute:   cfg.Limits.ConnectionsPerMinute,
		LoginFailuresPerMinute: cfg.Limits.LoginFailuresPerMinute,
	}
}

// SetAudit records connections, logins and file commands. Call it before Serve.
func (s *Server) SetAudit(audit *slog.Logger) { s.audit = audit }

// Reload applies the settings that can change while running: the tunnel
// password, the access rules and the limits.
func (s *Server) Reload(cfg config.Config) error {
	if err := s.guard.Set(rulesOf(cfg)); err != nil {
		return err
	}
	s.authenticator.Store(auth.New(cfg.Auth.PasswordHash))
	s.bandwidth.SetRate(cfg.Limits.BytesPerSecond)
	s.perStream.Store(cfg.Limits.BytesPerSecondPerTransfer)
	return nil
}

// Stats returns the server's counters.
func (s *Server) Stats() *stats.Collector { return s.stats }

// Ready reports whether the FTP server accepts connections.
func (s *Server) Ready(ctx context.Context) error {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", s.cfg.Server.FTPServerAddr)
	if err != nil {
		s.logger.WithError(err).Warn("readiness check failed")
		return err
	}
	return conn.Close()
}

// Serve accepts connections until ctx is cancelled. It then stops listening and
// gives running transfers server.shutdown_timeout to finish.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	// Sessions outlive ctx while their transfers finish.
	connCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	filled := make(chan struct{})
	go func() {
		defer close(filled)
		s.pool.maintain(connCtx)
	}()
	defer func() {
		s.transfers.wait(s.cfg.Server.ShutdownTimeout)
		cancel()
		s.shutdown()
		<-filled
	}()
	defer context.AfterFunc(ctx, func() { _ = ln.Close() })()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return nil
			}
			s.logger.WithError(err).Warn("accept failed")
			continue
		}

		if why := s.guard.Admit(conn.RemoteAddr()); why != "" {
			s.logger.WithField("remote", conn.RemoteAddr().String()).Warn("refused: " + why)
			s.audit.Warn("refused", "remote", conn.RemoteAddr().String(), "reason", why)
			s.stats.Reject()
			_ = conn.Close()
			continue
		}

		if !s.registerConn(conn) {
			s.logger.WithField("remote", conn.RemoteAddr().String()).Warn("max connections reached, closing connection")
			s.stats.Reject()
			_ = conn.Close()
			continue
		}

		s.wg.Add(1)
		go func(c net.Conn) {
			defer s.wg.Done()
			defer s.unregisterConn(c)
			// Whatever happened, the connection ends here.
			defer c.Close()
			if err := s.handleConn(connCtx, c); err != nil {
				log := s.logger.WithError(err).WithField("remote", c.RemoteAddr().String())
				if errors.Is(err, io.EOF) {
					log.Debug("connection closed before it said anything") // e.g. a port check
				} else {
					log.Warn("connection failed")
				}
			}
		}(conn)
	}
}

func (s *Server) handleConn(ctx context.Context, tunnelConn net.Conn) error {
	remote := tunnelConn.RemoteAddr()
	if s.cfg.Auth.Enabled {
		err := auth.HandshakeServer(tunnelConn, s.authenticator.Load(), s.cfg.Server.Timeout)
		if errors.Is(err, auth.ErrAuthFailed) {
			s.guard.LoginFailed(remote)
		} else if err == nil && s.guard.Blocked(remote) {
			// Guesses sent side by side must not get through after the limit.
			err = errors.New("too many failed logins")
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				s.stats.LoginFailed()
				s.audit.Warn("login failed", "remote", remote.String(), "reason", err.Error())
			}
			return fmt.Errorf("auth handshake: %w", err)
		}
	}

	port, level, err := s.readOpen(tunnelConn)
	if err != nil {
		return err
	}
	if port != 0 {
		return s.handleData(ctx, tunnelConn, port, level)
	}
	return s.handleControl(ctx, newServerFrames(tunnelConn))
}

// readOpen reads what the client wants: port 0 for a command connection, else
// the data port, and the gzip level to use on it.
func (s *Server) readOpen(conn net.Conn) (port, level int, err error) {
	if s.cfg.Server.Timeout > 0 {
		_ = conn.SetReadDeadline(time.Now().Add(s.cfg.Server.Timeout))
		defer conn.SetReadDeadline(time.Time{})
	}
	msg, err := protocol.DecodeLimit(conn, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("read open message: %w", err)
	}
	if msg.Type != protocol.MsgOpen {
		return 0, 0, errors.New("expected an open message")
	}
	if len(msg.Payload) == 0 {
		return 0, 0, nil
	}
	text, zip, compressed := strings.Cut(string(msg.Payload), " z")
	port, err = strconv.Atoi(text)
	if err != nil || port < 1 || port > 65535 {
		return 0, 0, errors.New("bad data port")
	}
	if compressed {
		level, err = strconv.Atoi(zip)
		if err != nil || level < 1 || level > 9 {
			return 0, 0, errors.New("bad compression level")
		}
	}
	return port, level, nil
}

// handleControl carries one FTP command connection. The FTP server applies its
// own idle limit to it; it must stay open while a long transfer runs.
func (s *Server) handleControl(ctx context.Context, tunnelConn net.Conn) (err error) {
	defer tunnelConn.Close()
	acquireCtx, cancel := context.WithTimeout(ctx, s.cfg.Server.Timeout)
	defer cancel()
	ftpConn, err := s.pool.Acquire(acquireCtx)
	if err != nil {
		_, _ = io.WriteString(tunnelConn, "421 The FTP server is not available.\r\n")
		s.stats.DialFailed()
		return fmt.Errorf("dial ftp server: %w", err)
	}
	defer s.pool.Release(ftpConn)
	defer context.AfterFunc(ctx, func() { _ = ftpConn.Close() })()

	count := s.stats.Open(stats.Session, tunnelConn.RemoteAddr().String())
	s.logger.WithFields(logrus.Fields{
		"id":     count.ID,
		"remote": tunnelConn.RemoteAddr().String(),
		"ftp":    s.cfg.Server.FTPServerAddr,
	}).Info("ftp session started")
	defer func() { s.logger.WithFields(count.Close(err)).Info("ftp session ended") }()

	count.OnKill(func() {
		_ = tunnelConn.Close()
		_ = ftpConn.Close()
	})
	client := host(tunnelConn.RemoteAddr())
	audit := s.audit.With("id", count.ID, "remote", tunnelConn.RemoteAddr().String())
	audit.Info("session started")
	defer audit.Info("session ended")

	var writing sync.Mutex // replies come from both directions
	reply := func(b []byte) error {
		writing.Lock()
		defer writing.Unlock()
		_, err := tunnelConn.Write(b)
		return err
	}
	done := make(chan error, 2)
	go func() {
		done <- eachLine(tunnelConn, func(line []byte) error {
			verb, arg := command(line)
			switch verb {
			// The client refuses these too, but a modified one would not, and
			// they let the FTP server be aimed at other hosts.
			case "PORT", "EPRT":
				audit.Warn("active mode refused")
				return reply([]byte("502 Use passive mode through this tunnel.\r\n"))
			case "USER", "RETR", "STOR", "STOU", "APPE", "DELE", "RNFR", "RNTO", "MKD", "RMD":
				audit.Info("command", "verb", verb, "argument", arg)
			}
			_, err := ftpConn.Write(line)
			return err
		})
	}()
	go func() {
		done <- eachLine(ftpConn, func(line []byte) error {
			// Noted before the client sees it, so the port is ready in time.
			if port, _, ok := passivePort(string(line)); ok {
				s.allow(client, port)
			}
			return reply(line)
		})
	}()

	err = <-done
	_ = tunnelConn.Close()
	_ = ftpConn.Close()
	<-done
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

// handleData carries one listing or transfer, only to a port the FTP server has
// just announced, so that the tunnel cannot be used to reach anything else.
func (s *Server) handleData(ctx context.Context, tunnelConn net.Conn, port, level int) error {
	if !s.claim(host(tunnelConn.RemoteAddr()), port) {
		return fmt.Errorf("data port %d was not announced by the ftp server", port)
	}
	host, _, err := net.SplitHostPort(s.cfg.Server.FTPServerAddr)
	if err != nil {
		return fmt.Errorf("ftp server address: %w", err)
	}
	dialer := &net.Dialer{Timeout: s.cfg.Server.Timeout}
	ftpConn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		s.stats.DialFailed()
		return fmt.Errorf("dial ftp data port: %w", err)
	}
	defer context.AfterFunc(ctx, func() { _ = ftpConn.Close() })()
	defer s.transfers.start()()

	remote := tunnelConn.RemoteAddr().String()
	count := s.stats.Open(stats.Transfer, remote)
	ended := make(chan struct{})
	var once sync.Once
	end := func() { once.Do(func() { close(ended) }) }
	count.OnKill(func() {
		end()
		_ = tunnelConn.Close()
		_ = ftpConn.Close()
	})

	near := tunnelConn
	if level != 0 {
		if near, err = newZipped(tunnelConn, level); err != nil {
			count.Close(err)
			return err
		}
	}
	buckets := []*guard.Bucket{s.bandwidth, guard.NewBucket(s.perStream.Load())}
	err = relay(
		&limited{&counted{near, count.Up}, buckets, ended},
		&limited{&counted{ftpConn, count.Down}, buckets, ended},
		s.cfg.Server.IdleTimeout)
	end()
	fields := count.Close(err)
	s.logger.WithFields(fields).Info("transfer ended")
	s.audit.Info("transfer ended", "id", count.ID, "remote", remote, "bytes_up", fields["bytes_up"],
		"bytes_down", fields["bytes_down"], "duration", fields["duration"], "ok", err == nil)
	return err
}

// How long an announced data port may be claimed.
const announcedFor = time.Minute

// announced is a data port, and the address of the client it was told to.
type announced struct {
	client string
	port   int
}

func host(a net.Addr) string {
	h, _, err := net.SplitHostPort(a.String())
	if err != nil {
		return a.String()
	}
	return h
}

func (s *Server) allow(client string, port int) {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	now := time.Now()
	for p, until := range s.announced {
		if now.After(until) {
			delete(s.announced, p)
		}
	}
	s.announced[announced{client, port}] = now.Add(announcedFor)
}

// claim takes an announced port; each announcement is good for one connection.
func (s *Server) claim(client string, port int) bool {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	key := announced{client, port}
	until, ok := s.announced[key]
	delete(s.announced, key)
	return ok && time.Now().Before(until)
}

func (s *Server) registerConn(c net.Conn) bool {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	if s.maxConn > 0 && len(s.conns) >= s.maxConn {
		return false
	}
	id := atomic.AddUint64(&s.nextID, 1)
	s.conns[id] = c
	return true
}

func (s *Server) unregisterConn(c net.Conn) {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	for id, conn := range s.conns {
		if conn == c {
			delete(s.conns, id)
			return
		}
	}
}

func (s *Server) shutdown() {
	s.connMu.Lock()
	for _, c := range s.conns {
		_ = c.Close()
	}
	s.conns = make(map[uint64]net.Conn)
	s.connMu.Unlock()
	s.wg.Wait()
}
