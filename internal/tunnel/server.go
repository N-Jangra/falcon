package tunnel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/njangra/falcon-tunnel/internal/auth"
	"github.com/njangra/falcon-tunnel/internal/config"
	"github.com/njangra/falcon-tunnel/pkg/protocol"
	"github.com/sirupsen/logrus"
)

// Server authenticates clients and carries their FTP sessions to an FTP server.
type Server struct {
	cfg           config.Config
	authenticator *auth.Authenticator
	logger        *logrus.Logger

	conns   map[uint64]net.Conn
	connMu  sync.Mutex
	nextID  uint64
	maxConn int
	wg      sync.WaitGroup

	pool *connPool

	announced map[int]time.Time // guarded by connMu
}

// NewServer constructs a Server.
func NewServer(cfg config.Config, authenticator *auth.Authenticator, logger *logrus.Logger) *Server {
	if authenticator == nil {
		authenticator = auth.New(cfg.Auth.PasswordHash)
	}
	if logger == nil {
		logger = logrus.New()
	}
	pool := newConnPool(cfg.Server.FTPServerAddr, cfg.Server.Timeout, cfg.Server.IdleTimeout, cfg.Server.PoolSize)
	return &Server{
		cfg:           cfg,
		authenticator: authenticator,
		logger:        logger,
		conns:         make(map[uint64]net.Conn),
		maxConn:       cfg.Server.MaxConnections,
		pool:          pool,
		announced:     make(map[int]time.Time),
	}
}

// Serve begins accepting connections on the provided listener until ctx is cancelled.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	defer s.shutdown()
	defer s.pool.Close()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return nil
			}
			s.logger.WithError(err).Warn("accept failed")
			continue
		}

		if !s.registerConn(conn) {
			s.logger.WithField("remote", conn.RemoteAddr().String()).Warn("max connections reached, closing connection")
			_ = conn.Close()
			continue
		}

		s.wg.Add(1)
		go func(c net.Conn) {
			defer s.wg.Done()
			defer s.unregisterConn(c)
			if err := s.handleConn(ctx, c); err != nil {
				s.logger.WithError(err).WithField("remote", c.RemoteAddr().String()).Warn("connection failed")
			}
		}(conn)
	}
}

func (s *Server) handleConn(ctx context.Context, tunnelConn net.Conn) error {
	if s.cfg.Auth.Enabled {
		if err := auth.HandshakeServer(tunnelConn, s.authenticator, s.cfg.Server.Timeout); err != nil {
			return fmt.Errorf("auth handshake: %w", err)
		}
	}

	port, err := s.readOpen(tunnelConn)
	if err != nil {
		return err
	}
	if port != 0 {
		return s.handleData(ctx, tunnelConn, port)
	}
	return s.handleControl(ctx, tunnelConn)
}

// readOpen reads what the client wants: 0 for a command connection, else the
// data port.
func (s *Server) readOpen(conn net.Conn) (int, error) {
	if s.cfg.Server.Timeout > 0 {
		_ = conn.SetReadDeadline(time.Now().Add(s.cfg.Server.Timeout))
		defer conn.SetReadDeadline(time.Time{})
	}
	msg, err := protocol.Decode(conn)
	if err != nil {
		return 0, fmt.Errorf("read open message: %w", err)
	}
	if msg.Type != protocol.MsgOpen {
		return 0, errors.New("expected an open message")
	}
	if len(msg.Payload) == 0 {
		return 0, nil
	}
	port, err := strconv.Atoi(string(msg.Payload))
	if err != nil || port < 1 || port > 65535 {
		return 0, errors.New("bad data port")
	}
	return port, nil
}

// handleControl carries one FTP command connection. The FTP server applies its
// own idle limit to it; it must stay open while a long transfer runs.
func (s *Server) handleControl(ctx context.Context, tunnelConn net.Conn) error {
	acquireCtx, cancel := context.WithTimeout(ctx, s.cfg.Server.Timeout)
	defer cancel()
	ftpConn, err := s.pool.Acquire(acquireCtx)
	if err != nil {
		return fmt.Errorf("dial ftp server: %w", err)
	}
	defer s.pool.Release(ftpConn, false)
	defer context.AfterFunc(ctx, func() { _ = ftpConn.Close() })()

	s.logger.WithFields(logrus.Fields{
		"remote": tunnelConn.RemoteAddr().String(),
		"ftp":    s.cfg.Server.FTPServerAddr,
	}).Info("ftp session started")

	done := make(chan error, 2)
	go func() {
		_, err := io.Copy(ftpConn, tunnelConn)
		done <- err
	}()
	go func() {
		done <- eachLine(ftpConn, func(line []byte) error {
			// Noted before the client sees it, so the port is ready in time.
			if port, _, ok := passivePort(string(line)); ok {
				s.allow(port)
			}
			_, err := tunnelConn.Write(line)
			return err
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
func (s *Server) handleData(ctx context.Context, tunnelConn net.Conn, port int) error {
	if !s.claim(port) {
		return fmt.Errorf("data port %d was not announced by the ftp server", port)
	}
	host, _, err := net.SplitHostPort(s.cfg.Server.FTPServerAddr)
	if err != nil {
		return fmt.Errorf("ftp server address: %w", err)
	}
	dialer := &net.Dialer{Timeout: s.cfg.Server.Timeout}
	ftpConn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return fmt.Errorf("dial ftp data port: %w", err)
	}
	defer context.AfterFunc(ctx, func() { _ = ftpConn.Close() })()
	return relay(tunnelConn, ftpConn, s.cfg.Server.IdleTimeout)
}

// How long an announced data port may be claimed.
const announcedFor = time.Minute

func (s *Server) allow(port int) {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	now := time.Now()
	for p, until := range s.announced {
		if now.After(until) {
			delete(s.announced, p)
		}
	}
	s.announced[port] = now.Add(announcedFor)
}

// claim takes an announced port; each announcement is good for one connection.
func (s *Server) claim(port int) bool {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	until, ok := s.announced[port]
	delete(s.announced, port)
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
