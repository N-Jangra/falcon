package app

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/njangra/falcon-tunnel/internal/config"
	"github.com/njangra/falcon-tunnel/internal/tunnel"
)

// Server runs the tunnel server until ctx ends. A value on hup reloads.
func Server(ctx context.Context, args []string, hup <-chan os.Signal) error {
	var apply func(config.Config) error
	p, err := setup("falcon-tunnel-server", args, nil, config.BuildServer, &apply)
	if err != nil {
		return err
	}
	defer p.stop()
	cfg := p.cfg
	p.log.WithFields(map[string]any{
		"listen": cfg.Server.ListenAddr, "ftp": cfg.Server.FTPServerAddr, "tls": cfg.TLS.Enabled,
	}).Info("server configuration loaded")

	tlsCfg, err := config.ServerTLSConfig(cfg.TLS)
	if err != nil {
		return fmt.Errorf("tls config: %w", err)
	}
	ln, err := net.Listen("tcp", cfg.Server.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer ln.Close()
	if tlsCfg != nil {
		if until, err := config.CertExpiry(cfg.TLS.CertFile); err == nil && time.Until(until) < 30*24*time.Hour {
			p.log.Warnf("certificate expires %s", until.Format("2006-01-02"))
		}
		ln = tls.NewListener(ln, tlsCfg)
	}

	server := tunnel.NewServer(*cfg, nil, p.log)
	server.SetAudit(p.audit)
	apply = server.Reload
	if err := p.pages(server.Stats(), server.Ready, hup); err != nil {
		return err
	}
	p.log.Infof("listening on %s", ln.Addr())
	return server.Serve(ctx, ln)
}

// Client runs the tunnel client until ctx ends. password, if not empty, is used
// unless a flag gives one.
func Client(ctx context.Context, args []string, password string, hup <-chan os.Signal) error {
	var apply func(config.Config) error
	p, err := setup("falcon-tunnel-client", args, func(ov *config.Overrides) {
		if password != "" && ov.ClientPassword == nil {
			ov.ClientPassword = &password
		}
	}, config.BuildClient, &apply)
	if err != nil {
		return err
	}
	defer p.stop()
	cfg := p.cfg
	p.log.WithFields(map[string]any{
		"server": cfg.Client.TunnelAddr, "port": cfg.Client.LocalFTPPort, "tls": cfg.TLS.Enabled,
	}).Info("client configuration loaded")

	tlsCfg, err := config.ClientTLSConfig(cfg.TLS)
	if err != nil {
		return fmt.Errorf("tls config: %w", err)
	}
	client := tunnel.NewClient(*cfg, p.log, tlsCfg)
	client.SetAudit(p.audit)
	apply = client.Reload
	if err := p.pages(client.Stats(), client.Ready, hup); err != nil {
		return err
	}
	return client.Start(ctx)
}
