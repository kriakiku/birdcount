package main

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
)

const (
	clickBrowser   = "browser"
	clickAutomated = "automated"
	valueOther     = "other"
	valueNone      = "none"
	valueMax       = 200
)

var (
	defaultPass = []string{"utm_*", "metadata_*"}
	automatedRE = regexp.MustCompile(`(?i)bot\b|bot/|crawl|spider|slurp|preview|headless|facebookexternalhit|whatsapp|curl|wget|python|okhttp|axios|node-fetch|go-http-client|java/`)
	metadataRE  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)
)

type click struct{ link, param, value string }

type clicks struct {
	mu      sync.Mutex
	pending map[click]int64
}

func (c *clicks) add(keys []click) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil {
		c.pending = map[click]int64{}
	}
	for _, key := range keys {
		c.pending[key]++
	}
}

func (c *clicks) drain() map[click]int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.pending
	c.pending = nil
	return out
}

func (c *collector) runLinks(context.Context) error {
	for key, count := range c.clicks.drain() {
		st := c.st.link(key.link)
		if key.param == "" {
			st.Clicks[key.value] += count
			continue
		}
		if st.Params[key.param] == nil {
			st.Params[key.param] = map[string]int64{}
		}
		st.Params[key.param][key.value] += count
	}
	return nil
}

func (l linkConfig) passes(name string) bool {
	pass := l.Pass
	if pass == nil {
		pass = defaultPass
	}
	for _, pattern := range pass {
		if prefix, ok := strings.CutSuffix(pattern, "*"); ok && strings.HasPrefix(name, prefix) || pattern == name {
			return true
		}
	}
	return false
}

func acceptable(name, value string) bool {
	if strings.HasPrefix(name, "metadata_") {
		return metadataRE.MatchString(value)
	}
	return value != "" && len(value) <= valueMax
}

func (l linkConfig) resolve(click url.Values) (string, url.Values) {
	target, err := url.Parse(l.URL)
	if err != nil {
		return l.URL, url.Values{}
	}
	query := target.Query()
	for name, value := range l.Params {
		query.Set(name, value)
	}
	for name := range click {
		if value := click.Get(name); l.passes(name) && acceptable(name, value) {
			query.Set(name, value)
		}
	}
	target.RawQuery = query.Encode()
	return target.String(), query
}

func (l linkConfig) keys(r *http.Request, query url.Values) []click {
	agent := r.UserAgent()
	if agent == "" || automatedRE.MatchString(agent) || strings.Contains(r.Header.Get("Sec-Purpose"), "prefetch") {
		return []click{{link: l.Name, value: clickAutomated}}
	}
	keys := []click{{link: l.Name, value: clickBrowser}}
	for param, known := range l.Count {
		value := valueOther
		if got := query.Get(param); got == "" {
			value = valueNone
		} else if slices.Contains(known, got) {
			value = got
		}
		keys = append(keys, click{l.Name, param, value})
	}
	return keys
}

func (c *collector) follow(w http.ResponseWriter, r *http.Request) {
	i := slices.IndexFunc(c.cfg.Links, func(l linkConfig) bool { return l.Name == r.PathValue("name") })
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	link := c.cfg.Links[i]
	target, query := link.resolve(r.URL.Query())
	if r.Method == http.MethodGet {
		c.clicks.add(link.keys(r, query))
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Location", target)
	w.WriteHeader(http.StatusFound)
}

func linkMetrics(e *exposition, l linkConfig, st *linkState) {
	if st == nil {
		st = &linkState{}
	}
	for _, client := range []string{clickBrowser, clickAutomated} {
		e.counter("birdcount_link_clicks_total", "Clicks on the link.", st.Clicks[client], "link", l.Name, "client", client)
	}
	for _, param := range slices.Sorted(maps.Keys(l.Count)) {
		for _, value := range append(slices.Clone(l.Count[param]), valueOther, valueNone) {
			e.counter("birdcount_link_param_clicks_total", "Browser clicks by tracking parameter.", st.Params[param][value], "link", l.Name, "param", param, "value", value)
		}
	}
}
