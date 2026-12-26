package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"
	_ "time/tzdata"
)

var version = "dev"

func main() {
	configPath := flag.String("config", "", "YAML or JSON file; without it only BIRDCOUNT_* variables are used")
	check := flag.Bool("check-config", false, "validate the configuration and exit")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}
	if flag.NArg() > 0 {
		fatal(fmt.Errorf("unexpected argument %q", flag.Arg(0)))
	}
	cfg, err := loadConfig(*configPath, os.Environ())
	if err != nil {
		fatal(err)
	}
	if *check {
		fmt.Println("configuration is valid")
		return
	}
	if err := run(cfg); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "birdcount:", err)
	os.Exit(1)
}

func run(cfg *config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if slices.ContainsFunc(cfg.Projects, func(p projectConfig) bool { return p.Images != nil }) {
		if err := haveTools(); err != nil {
			return err
		}
	}
	st, err := loadState(cfg.State)
	if err != nil {
		return err
	}
	if err := st.save(cfg.State); err != nil {
		return fmt.Errorf("state file is not writable: %w", err)
	}

	c := newCollector(cfg, st, newClient())
	c.publish()

	failed := make(chan error, 2)
	servers := []*http.Server{serve(cfg.Listen, c.internalHandler(), failed)}
	if cfg.PublicListen != "" {
		servers = append(servers, serve(cfg.PublicListen, c.publicHandler(), failed))
	}

	loopCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.loop(loopCtx)
	}()

	slog.Info("started", "version", version, "sources", len(c.sources))
	select {
	case err = <-failed:
	case <-ctx.Done():
	}
	cancel()
	<-done
	for _, s := range servers {
		stopCtx, release := context.WithTimeout(context.Background(), 5*time.Second)
		_ = s.Shutdown(stopCtx)
		release()
	}
	return errors.Join(err, c.finish(context.Background()))
}

func serve(addr string, h http.Handler, failed chan<- error) *http.Server {
	s := &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
	go func() {
		if err := s.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			failed <- err
		}
	}()
	return s
}
