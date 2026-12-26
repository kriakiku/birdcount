package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

type exposition struct {
	order    []string
	families map[string]*bytes.Buffer
}

var labelEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func (e *exposition) add(kind, name, help string, value float64, labels ...string) {
	buf := e.families[name]
	if buf == nil {
		buf = &bytes.Buffer{}
		fmt.Fprintf(buf, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
		e.families[name] = buf
		e.order = append(e.order, name)
	}
	buf.WriteString(name)
	for i := 0; i+1 < len(labels); i += 2 {
		sep := ","
		if i == 0 {
			sep = "{"
		}
		fmt.Fprintf(buf, `%s%s="%s"`, sep, labels[i], labelEscaper.Replace(labels[i+1]))
	}
	if len(labels) > 0 {
		buf.WriteByte('}')
	}
	fmt.Fprintf(buf, " %s\n", strconv.FormatFloat(value, 'f', -1, 64))
}

func (e *exposition) counter(name, help string, value int64, labels ...string) {
	e.add("counter", name, help, float64(value), labels...)
}

func (e *exposition) gauge(name, help string, value float64, labels ...string) {
	e.add("gauge", name, help, value, labels...)
}

func (c *collector) renderMetrics() []byte {
	e := &exposition{families: map[string]*bytes.Buffer{}}
	e.gauge("birdcount_build_info", "Running version.", 1, "version", version)
	if !c.saved.IsZero() {
		e.gauge("birdcount_state_saved_timestamp_seconds", "Last time the state file was written.", float64(c.saved.Unix()))
	}
	for _, s := range c.sources {
		if s.ran {
			up := 0.0
			if s.ok {
				up = 1
			}
			e.gauge("birdcount_source_up", "Whether the last run of the source worked.", up, "source", s.kind, "name", s.name)
		}
		if !s.succeeded.IsZero() {
			e.gauge("birdcount_source_last_success_timestamp_seconds", "Last successful run of the source.", float64(s.succeeded.Unix()), "source", s.kind, "name", s.name)
		}
	}
	for _, p := range c.cfg.Projects {
		st := c.st.Projects[p.Name]
		if st == nil {
			st = &projectState{}
		}
		c.projectMetrics(e, p, st)
		for _, l := range p.Links {
			linkMetrics(e, p.Name, l, st.Links[l.Name])
		}
	}
	for _, s := range c.cfg.Sponsors {
		if st := c.st.Sponsors[s.Name]; st != nil {
			sponsorMetrics(e, s.Name, st)
		}
	}
	var out bytes.Buffer
	for _, name := range e.order {
		out.Write(e.families[name].Bytes())
	}
	return out.Bytes()
}

func (c *collector) projectMetrics(e *exposition, p projectConfig, st *projectState) {
	for _, from := range []string{"cache", "servers"} {
		if value, ok := publicValues["from_"+from](p, st); ok {
			e.counter("birdcount_served_total", "Successful answers from the CDN cache and requests that reached the servers.", value, "project", p.Name, "from", from)
		}
	}
	const missed, missedHelp = "birdcount_missed_seconds_total", "Time that could not be counted because the source no longer has it."
	if cf := st.Cloudflare; cf != nil && p.Cloudflare != nil {
		for _, key := range slices.Sorted(maps.Keys(cf.Requests)) {
			cache, status, _ := strings.Cut(key, "/")
			e.counter("birdcount_cloudflare_requests_total", "Requests seen by Cloudflare.", cf.Requests[key], "project", p.Name, "cache", cache, "status", status)
		}
		e.gauge("birdcount_counted_until_timestamp_seconds", "End of the last counted window.", float64(cf.Until.Unix()), "project", p.Name, "source", "cloudflare")
		e.counter(missed, missedHelp, cf.Missed, "project", p.Name, "source", "cloudflare")
	}
	if o := st.Origin; o != nil && p.Origin != nil {
		e.gauge("birdcount_counted_until_timestamp_seconds", "End of the last counted window.", float64(o.Until.Unix()), "project", p.Name, "source", "origin")
		e.counter(missed, missedHelp, o.Missed, "project", p.Name, "source", "origin")
	}
	if r := st.Repo; r != nil && p.GitHub != "" {
		e.gauge("birdcount_github_stars", "Stars of the repository.", float64(r.Stars), "project", p.Name)
		e.gauge("birdcount_github_forks", "Forks of the repository.", float64(r.Forks), "project", p.Name)
		e.gauge("birdcount_github_watchers", "Watchers of the repository.", float64(r.Watchers), "project", p.Name)
		e.gauge("birdcount_github_open_issues", "Open issues and pull requests.", float64(r.OpenIssues), "project", p.Name)
	}
	if t := st.Traffic; t != nil && p.GitHub != "" {
		e.counter("birdcount_github_views_total", "Page views of the repository.", t.Views.total(), "project", p.Name)
		e.counter("birdcount_github_clones_total", "Clones of the repository.", t.Clones.total(), "project", p.Name)
		e.gauge("birdcount_github_view_uniques_14d", "Unique visitors in the last 14 days.", float64(t.ViewUniques), "project", p.Name)
		e.gauge("birdcount_github_clone_uniques_14d", "Unique cloners in the last 14 days.", float64(t.CloneUniques), "project", p.Name)
		e.gauge("birdcount_github_view_uniques_1d", "Unique visitors on the last full day GitHub reports.", float64(t.ViewUniquesDay), "project", p.Name)
		e.gauge("birdcount_github_clone_uniques_1d", "Unique cloners on the last full day GitHub reports.", float64(t.CloneUniquesDay), "project", p.Name)
		for _, r := range t.Paths {
			e.gauge("birdcount_github_path_views_14d", "Views by page in the last 14 days, top 10.", float64(r.Count), "project", p.Name, "path", r.Path)
			e.gauge("birdcount_github_path_uniques_14d", "Unique visitors by page in the last 14 days, top 10.", float64(r.Uniques), "project", p.Name, "path", r.Path)
		}
		for _, r := range t.Referrers {
			e.gauge("birdcount_github_referrer_views_14d", "Views by referrer in the last 14 days, top 10.", float64(r.Count), "project", p.Name, "referrer", r.Name)
			e.gauge("birdcount_github_referrer_uniques_14d", "Unique visitors by referrer in the last 14 days, top 10.", float64(r.Uniques), "project", p.Name, "referrer", r.Name)
		}
	}
	for _, d := range []struct{ value, from string }{
		{"release_downloads", "github_releases"},
		{"npm_downloads", "npm"},
		{"crates_downloads", "crates"},
		{"docker_pulls", "docker"},
	} {
		if value, ok := publicValues[d.value](p, st); ok {
			e.counter("birdcount_downloads_total", "Downloads by registry.", value, "project", p.Name, "from", d.from)
		}
	}
}

func sponsorMetrics(e *exposition, name string, st *sponsorState) {
	if st.Recurring != nil && st.OneTime != nil {
		e.gauge("birdcount_sponsors", "Active sponsors.", float64(*st.Recurring), "account", name, "kind", "recurring")
		e.gauge("birdcount_sponsors", "Active sponsors.", float64(*st.OneTime), "account", name, "kind", "one_time")
	}
	if st.MonthlyCents != nil {
		e.gauge("birdcount_sponsors_monthly_income_usd", "Estimated monthly income.", float64(*st.MonthlyCents)/100, "account", name)
	}
	if st.PayoutCents != nil {
		e.gauge("birdcount_sponsors_next_payout_usd", "Estimated next payout.", float64(*st.PayoutCents)/100, "account", name)
	}
	if st.LifetimeCents != nil {
		e.gauge("birdcount_sponsors_lifetime_usd", "Everything received so far.", float64(*st.LifetimeCents)/100, "account", name)
	}
	for _, event := range slices.Sorted(maps.Keys(st.Events)) {
		e.counter("birdcount_sponsor_events_total", "Sponsorship events.", st.Events[event], "account", name, "event", event)
	}
}

type publicValue func(projectConfig, *projectState) (int64, bool)

var publicValues map[string]publicValue

func init() {
	fromCache := func(p projectConfig, st *projectState) (int64, bool) {
		if p.Cloudflare == nil || st.Cloudflare == nil {
			return 0, false
		}
		return p.Cloudflare.Base + st.Cloudflare.fromCache(), true
	}
	fromServers := func(p projectConfig, st *projectState) (int64, bool) {
		if p.Origin == nil || st.Origin == nil {
			return 0, false
		}
		return p.Origin.Base + st.Origin.Requests, true
	}
	repo := func(pick func(*repoState) int64) publicValue {
		return func(p projectConfig, st *projectState) (int64, bool) {
			if p.GitHub == "" || st.Repo == nil {
				return 0, false
			}
			return pick(st.Repo), true
		}
	}
	traffic := func(pick func(*trafficState) int64) publicValue {
		return func(p projectConfig, st *projectState) (int64, bool) {
			if p.GitHub == "" || st.Traffic == nil {
				return 0, false
			}
			return pick(st.Traffic), true
		}
	}
	publicValues = map[string]publicValue{
		"from_cache":   fromCache,
		"from_servers": fromServers,
		"served": func(p projectConfig, st *projectState) (int64, bool) {
			cache, haveCache := fromCache(p, st)
			servers, haveServers := fromServers(p, st)
			complete := haveCache == (p.Cloudflare != nil) && haveServers == (p.Origin != nil)
			return cache + servers, complete && (haveCache || haveServers)
		},
		"stars":  repo(func(r *repoState) int64 { return r.Stars }),
		"forks":  repo(func(r *repoState) int64 { return r.Forks }),
		"views":  traffic(func(t *trafficState) int64 { return t.Views.total() }),
		"clones": traffic(func(t *trafficState) int64 { return t.Clones.total() }),
		"release_downloads": func(p projectConfig, st *projectState) (int64, bool) {
			var sum int64
			for _, count := range st.Releases {
				sum += count
			}
			return sum, p.GitHub != "" && st.Releases != nil
		},
		"npm_downloads": func(p projectConfig, st *projectState) (int64, bool) {
			if p.NPM == "" || st.NPM == nil {
				return 0, false
			}
			return st.NPM.total(), true
		},
		"crates_downloads": func(p projectConfig, st *projectState) (int64, bool) {
			if p.Crates == "" || st.Crates == nil {
				return 0, false
			}
			return *st.Crates, true
		},
		"docker_pulls": func(p projectConfig, st *projectState) (int64, bool) {
			if p.Docker == "" || st.Docker == nil {
				return 0, false
			}
			return *st.Docker, true
		},
	}
}

func (c *collector) publicCounts(p projectConfig) map[string]int64 {
	out := map[string]int64{}
	if st := c.st.Projects[p.Name]; st != nil {
		for field, value := range p.Public {
			if count, ok := publicValues[value](p, st); ok {
				out[field] = count
			}
		}
	}
	return out
}

func (c *collector) renderPublic(p projectConfig) []byte {
	out := map[string]any{"version": 1, "generated_at": c.now().UTC().Format(time.RFC3339)}
	for field, count := range c.publicCounts(p) {
		out[field] = count
	}
	data, err := json.Marshal(out)
	if err != nil {
		panic(err)
	}
	return append(data, '\n')
}
