package main

import (
	"context"
	"fmt"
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

type click struct{ project, link, param, value string }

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
		st := c.st.project(key.project).link(key.link)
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

func (l linkConfig) keys(project string, r *http.Request, query url.Values) []click {
	agent := r.UserAgent()
	if agent == "" || automatedRE.MatchString(agent) || strings.Contains(r.Header.Get("Sec-Purpose"), "prefetch") {
		return []click{{project: project, link: l.Name, value: clickAutomated}}
	}
	keys := []click{{project: project, link: l.Name, value: clickBrowser}}
	for param, known := range l.Count {
		value := valueOther
		if got := query.Get(param); got == "" {
			value = valueNone
		} else if slices.Contains(known, got) {
			value = got
		}
		keys = append(keys, click{project, l.Name, param, value})
	}
	return keys
}

func (c *collector) findLink(project, name string) (linkConfig, bool) {
	for _, p := range c.cfg.Projects {
		if p.Name == project {
			for _, l := range p.Links {
				if l.Name == name {
					return l, true
				}
			}
		}
	}
	return linkConfig{}, false
}

func (c *collector) follow(w http.ResponseWriter, r *http.Request) {
	project := r.PathValue("project")
	link, ok := c.findLink(project, r.PathValue("name"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	target, query := link.resolve(r.URL.Query())
	if r.Method == http.MethodGet {
		c.clicks.add(link.keys(project, r, query))
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Location", target)
	w.WriteHeader(http.StatusFound)
}

func linkMetrics(e *exposition, project string, l linkConfig, st *linkState) {
	if st == nil {
		st = &linkState{}
	}
	for _, client := range []string{clickBrowser, clickAutomated} {
		e.counter("birdcount_link_clicks_total", "Clicks on the link.", st.Clicks[client], "project", project, "link", l.Name, "client", client)
	}
	for _, param := range slices.Sorted(maps.Keys(l.Count)) {
		for _, value := range append(slices.Clone(l.Count[param]), valueOther, valueNone) {
			e.counter("birdcount_link_param_clicks_total", "Browser clicks by tracking parameter.", st.Params[param][value], "project", project, "link", l.Name, "param", param, "value", value)
		}
	}
}

func validateLinks(links []linkConfig) []error {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	seen := map[string]bool{}
	for i, l := range links {
		at := fmt.Sprintf("links[%d]", i)
		if !nameRE.MatchString(l.Name) {
			fail("%s.name: %q must use a-z, 0-9, - and _", at, l.Name)
		}
		if seen[l.Name] {
			fail("%s.name: %q is used twice", at, l.Name)
		}
		seen[l.Name] = true
		if !plainURL(l.URL) {
			fail("%s.url: must be an http or https address", at)
		}
		for _, name := range slices.Sorted(maps.Keys(l.Params)) {
			if !paramRE.MatchString(name) || !acceptable(name, l.Params[name]) {
				fail("%s.params.%s: the name or the value is not valid", at, name)
			}
		}
		for _, pattern := range l.Pass {
			if !paramRE.MatchString(strings.TrimSuffix(pattern, "*")) {
				fail("%s.pass: %q must be a name or a prefix with * at the end", at, pattern)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(l.Count)) {
			if _, fixed := l.Params[name]; !fixed && !l.passes(name) {
				fail("%s.count.%s: this parameter is never set, add it to params or pass", at, name)
			}
			known := map[string]bool{}
			for _, value := range l.Count[name] {
				switch {
				case !acceptable(name, value):
					fail("%s.count.%s: %q is not valid", at, name, value)
				case value == valueOther || value == valueNone:
					fail("%s.count.%s: %q is reserved", at, name, value)
				case known[value]:
					fail("%s.count.%s: %q is used twice", at, name, value)
				}
				known[value] = true
			}
		}
	}
	return errs
}
