package main

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"sync/atomic"
	"time"
)

const (
	retryAfter = 5 * time.Minute
	runLimit   = 5 * time.Minute
)

type source struct {
	kind, name string
	every      time.Duration
	run        func(context.Context) error
	next       time.Time
	ran, ok    bool
	succeeded  time.Time
}

type page struct {
	metrics []byte
	public  map[string][]byte
	cards   []byte
}

type collector struct {
	cfg       *config
	st        *state
	api       *client
	now       func() time.Time
	sources   []*source
	retention map[string]time.Duration
	saved     time.Time
	clicks    clicks
	links     *source
	images    imageStore
	cards     map[string]*card
	page      atomic.Pointer[page]
}

func newCollector(cfg *config, st *state, api *client) *collector {
	c := &collector{cfg: cfg, st: st, api: api, now: time.Now, retention: map[string]time.Duration{}, cards: map[string]*card{}}
	add := func(kind, name string, every time.Duration, run func(context.Context) error) {
		c.sources = append(c.sources, &source{kind: kind, name: name, every: every, run: run})
	}
	for _, p := range cfg.Projects {
		if p.Cloudflare != nil {
			add("cloudflare", p.Name, 5*time.Minute, func(ctx context.Context) error { return c.runCloudflare(ctx, p) })
		}
		if p.Origin != nil {
			add("origin", p.Name, 5*time.Minute, func(ctx context.Context) error { return c.runOrigin(ctx, p) })
		}
		if p.GitHub != "" {
			add("github_repo", p.Name, 15*time.Minute, func(ctx context.Context) error { return c.runRepo(ctx, p) })
			add("github_releases", p.Name, time.Hour, func(ctx context.Context) error { return c.runReleases(ctx, p) })
			if cfg.github(p.GitHubTokenFile).set() {
				add("github_traffic", p.Name, time.Hour, func(ctx context.Context) error { return c.runTraffic(ctx, p) })
			}
		}
		if p.NPM != "" {
			add("npm", p.Name, time.Hour, func(ctx context.Context) error { return c.runNPM(ctx, p) })
		}
		if p.Crates != "" {
			add("crates", p.Name, time.Hour, func(ctx context.Context) error { return c.runCrates(ctx, p) })
		}
		if p.Docker != "" {
			add("docker", p.Name, time.Hour, func(ctx context.Context) error { return c.runDocker(ctx, p) })
		}
		if p.Images != nil {
			if p.Images.Repo != "" {
				add("image_files", p.Name, time.Hour, func(ctx context.Context) error { return c.runImageFiles(ctx, p) })
			}
			add("images", p.Name, 5*time.Minute, func(ctx context.Context) error { return c.runImages(ctx, p) })
		}
	}
	for _, s := range cfg.Sponsors {
		add("sponsors", s.Name, time.Hour, func(ctx context.Context) error { return c.runSponsors(ctx, s) })
		add("sponsors_income", s.Name, time.Hour, func(ctx context.Context) error { return c.runIncome(ctx, s) })
		add("sponsors_events", s.Name, time.Hour, func(ctx context.Context) error { return c.runEvents(ctx, s) })
	}
	if slices.ContainsFunc(cfg.Projects, func(p projectConfig) bool { return len(p.Links) > 0 }) {
		c.links = &source{kind: "links", name: "all", every: time.Minute, run: c.runLinks}
		c.sources = append(c.sources, c.links)
	}
	return c
}

func (c *collector) finish(ctx context.Context) error {
	if err := c.runLinks(ctx); err != nil {
		return err
	}
	return c.st.save(c.cfg.State)
}

func (c *collector) loop(ctx context.Context) {
	for {
		wake := c.now().Add(time.Hour)
		for _, s := range c.sources {
			for _, due := range []*source{c.links, s} {
				if due != nil && !due.next.After(c.now()) {
					c.collect(ctx, due)
				}
			}
			if ctx.Err() != nil {
				return
			}
			if s.next.Before(wake) {
				wake = s.next
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(max(wake.Sub(c.now()), time.Second)):
		}
	}
}

func (c *collector) collect(ctx context.Context, s *source) {
	limited, cancel := context.WithTimeout(ctx, runLimit)
	err := s.run(limited)
	cancel()
	now := c.now()
	s.next = now.Add(s.every)
	if ctx.Err() == nil {
		s.ran, s.ok = true, err == nil
		if err != nil {
			s.next = now.Add(min(s.every, retryAfter))
			slog.Warn("source failed", "source", s.kind, "name", s.name, "error", err)
		} else {
			s.succeeded = now
		}
	}
	if err := c.st.save(c.cfg.State); err != nil {
		slog.Error("state is not saved, metrics are frozen", "error", err)
		return
	}
	c.saved = now
	c.publish()
}

func (c *collector) publish() {
	next := &page{metrics: c.renderMetrics(), public: map[string][]byte{}, cards: c.renderCards()}
	for _, p := range c.cfg.Projects {
		if len(p.Public) > 0 {
			next.public[p.Name] = c.renderPublic(p)
		}
	}
	c.page.Store(next)
}

func (c *collector) internalHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = w.Write(c.page.Load().metrics)
	})
	mux.HandleFunc("GET /healthz", healthy)
	return mux
}

func (c *collector) publicHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{project}/go/{name}", c.follow)
	mux.HandleFunc("GET /{project}/{file}", c.serveImage)
	mux.HandleFunc("GET /projects.json", c.serveCards)
	mux.HandleFunc("GET /{project}/stats.json", func(w http.ResponseWriter, r *http.Request) {
		body, ok := c.page.Load().public[r.PathValue("project")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		h := w.Header()
		h.Set("Content-Type", "application/json")
		h.Set("Cache-Control", "public, max-age=60")
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(body)
	})
	mux.HandleFunc("GET /healthz", healthy)
	return mux
}

func healthy(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) }
