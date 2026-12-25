// Package app is what the commands do, apart from the process itself.
package app

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"sync"

	"github.com/njangra/falcon-tunnel/internal/config"
	"github.com/njangra/falcon-tunnel/internal/logger"
	"github.com/njangra/falcon-tunnel/internal/stats"
	"github.com/njangra/falcon-tunnel/internal/web"
	"github.com/sirupsen/logrus"
)

// program is what the server and the client have in common.
type program struct {
	cfg    *config.Config
	log    *logrus.Logger
	audit  *slog.Logger
	close  []func()
	reload func() error

	mu       sync.Mutex
	password string // hash for the status pages
}

func (p *program) setPassword(hash string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.password = hash
}

func (p *program) getPassword() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.password
}

func (p *program) stop() {
	for i := len(p.close) - 1; i >= 0; i-- {
		p.close[i]()
	}
}

type build func(string, config.Overrides) (*config.Config, error)

// setup reads the flags and the configuration and opens the logs. apply is
// given the new configuration on a reload.
func setup(name string, args []string, env func(*config.Overrides), load build, apply *func(config.Config) error) (*program, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	flags := config.RegisterFlags(fs)
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	ov := config.OverridesFromFlags(flags)
	if env != nil {
		env(&ov)
	}
	path := ""
	if ov.ConfigPath != nil {
		path = *ov.ConfigPath
	}
	read := func() (*config.Config, error) { return load(path, ov) }

	cfg, err := read()
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	p := &program{cfg: cfg, audit: slog.New(slog.DiscardHandler)}
	log, closeLog, err := logger.Setup(cfg.Log)
	if err != nil {
		return nil, fmt.Errorf("logger: %w", err)
	}
	p.log = log
	if closeLog != nil {
		p.close = append(p.close, func() { _ = closeLog() })
	}
	if cfg.Log.AccessFile != "" {
		// It names users and files, so only the owner may read it.
		f, err := os.OpenFile(cfg.Log.AccessFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			p.stop()
			return nil, fmt.Errorf("open access log: %w", err)
		}
		p.audit = slog.New(slog.NewJSONHandler(f, nil))
		p.close = append(p.close, func() { _ = f.Close() })
	}

	var reloading sync.Mutex
	p.reload = func() error {
		reloading.Lock()
		defer reloading.Unlock()
		next, err := read()
		if err != nil {
			return fmt.Errorf("config: %w", err)
		}
		if err := (*apply)(*next); err != nil {
			return err
		}
		if level, err := logrus.ParseLevel(next.Log.Level); err == nil {
			log.SetLevel(level)
		}
		p.setPassword(next.Status.PasswordHash)
		log.Info("settings reloaded")
		p.audit.Info("settings reloaded")
		return nil
	}
	p.password = cfg.Status.PasswordHash
	return p, nil
}

// pages starts the statistics and, if configured, the status pages, and reloads
// when hup delivers. They are not tied to the shutdown signal, so that they stay
// up while transfers finish.
func (p *program) pages(counts *stats.Collector, ready func(context.Context) error, hup <-chan os.Signal) error {
	ctx, cancel := context.WithCancel(context.Background())
	p.close = append(p.close, cancel)
	go counts.Run(ctx, p.log, p.cfg.Status.LogInterval)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-hup:
				if err := p.reload(); err != nil {
					p.log.WithError(err).Warn("reload failed; the old settings stay")
				}
			}
		}
	}()
	if p.cfg.Status.ListenAddr == "" {
		return nil
	}
	stop, err := web.Start(p.cfg.Status.ListenAddr, web.Handler(web.Options{
		Stats: counts, Ready: ready, Password: p.getPassword, Dashboard: p.cfg.Status.Dashboard,
		Reload: p.reload, Logger: p.log,
	}), p.log)
	if err != nil {
		return fmt.Errorf("status pages: %w", err)
	}
	p.close = append(p.close, stop)
	return nil
}
