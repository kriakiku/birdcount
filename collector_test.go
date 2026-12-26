package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var testNow = time.Date(2026, 12, 26, 12, 7, 30, 0, time.UTC)

type fixture struct {
	*collector
	t   *testing.T
	mux *http.ServeMux
	at  time.Time
}

func newFixture(t *testing.T, cfg *config) *fixture {
	t.Helper()
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	api := &client{
		http: server.Client(), github: server.URL + "/gh", cloudflare: server.URL + "/cf",
		npm: server.URL + "/npm", crates: server.URL + "/crates", docker: server.URL + "/docker",
	}
	for i := range cfg.Projects {
		if o := cfg.Projects[i].Origin; o != nil {
			o.URL = server.URL + "/prom"
		}
	}
	cfg.State = filepath.Join(t.TempDir(), "state.json")
	st, err := loadState(cfg.State)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{collector: newCollector(cfg, st, api), t: t, mux: mux, at: testNow}
	f.now = func() time.Time { return f.at }
	return f
}

func (f *fixture) answer(pattern, body string) {
	f.mux.HandleFunc(pattern, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) })
}

func (f *fixture) runAll() {
	for _, s := range f.sources {
		f.collect(context.Background(), s)
	}
}

func (f *fixture) reload() {
	f.t.Helper()
	st, err := loadState(f.cfg.State)
	if err != nil {
		f.t.Fatal(err)
	}
	next := newCollector(f.cfg, st, f.api)
	next.now = f.now
	f.collector = next
	f.publish()
}

func (f *fixture) wantMetric(line string) {
	f.t.Helper()
	if !strings.Contains("\n"+string(f.page.Load().metrics), "\n"+line+"\n") {
		f.t.Errorf("no %q in\n%s", line, f.page.Load().metrics)
	}
}

func (f *fixture) wantNoMetric(name string) {
	f.t.Helper()
	if strings.Contains(string(f.page.Load().metrics), name) {
		f.t.Errorf("%q must not be exported", name)
	}
}

type cloudflareStub struct {
	retention time.Duration
	windows   []string
	queries   []string
	rows      string
	fail      bool
}

var geqRE = regexp.MustCompile(`datetime_geq:"([^"]+)",datetime_lt:"([^"]+)"`)

func (s *cloudflareStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Query string `json:"query"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if r.Header.Get("Authorization") != "Bearer cf-token" {
		http.Error(w, "no", http.StatusForbidden)
		return
	}
	if strings.Contains(body.Query, "settings") {
		_, _ = fmt.Fprintf(w, `{"data":{"viewer":{"zones":[{"settings":{"httpRequestsAdaptiveGroups":{"enabled":true,"notOlderThan":%d}}}]}},"errors":null}`, int(s.retention.Seconds()))
		return
	}
	if s.fail {
		_, _ = io.WriteString(w, `{"data":null,"errors":[{"message":"try later"}]}`)
		return
	}
	m := geqRE.FindStringSubmatch(body.Query)
	s.windows = append(s.windows, m[1]+" "+m[2])
	s.queries = append(s.queries, body.Query)
	_, _ = fmt.Fprintf(w, `{"data":{"viewer":{"zones":[{"httpRequestsAdaptiveGroups":[%s]}]}}}`, s.rows)
}

func row(cache string, status, count int) string {
	return fmt.Sprintf(`{"count":%d,"dimensions":{"cacheStatus":%q,"edgeResponseStatus":%d}}`, count, cache, status)
}

func cdnConfig() *config {
	return &config{
		CloudflareToken: "cf-token",
		PublicListen:    ":0",
		Projects: []projectConfig{{
			Name:       "icons",
			Cloudflare: &cloudflareConfig{Zone: testZone, Paths: []string{"/color/", "/mono/"}, Since: testNow.Add(-3 * time.Hour).Truncate(time.Hour), Base: 1000},
			Origin:     &originConfig{Query: "sum(increase(x[$window]))", Since: testNow.Add(-3 * time.Hour).Truncate(time.Hour), Base: 500},
			Public:     map[string]string{"icons_served": "served", "from_cache": "from_cache", "from_servers": "from_servers", "stars": "stars"},
		}},
	}
}

func (f *fixture) public() map[string]any {
	f.t.Helper()
	res := httptest.NewRecorder()
	f.publicHandler().ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/icons/stats.json", nil))
	var out map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		f.t.Fatalf("%d %s", res.Code, res.Body)
	}
	return out
}

func TestTrafficWindows(t *testing.T) {
	f := newFixture(t, cdnConfig())
	cf := &cloudflareStub{retention: 7 * 24 * time.Hour, rows: strings.Join([]string{
		row("hit", 200, 10), row("stale", 304, 2), row("hit", 404, 50), row("miss", 200, 70), row("revalidated", 200, 90),
	}, ",")}
	f.mux.Handle("/cf", cf)
	var spans []string
	f.mux.HandleFunc("/prom/api/v1/query", func(w http.ResponseWriter, r *http.Request) {
		spans = append(spans, r.FormValue("query")+"@"+r.FormValue("time"))
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1,"4.6"]}]}}`)
	})
	f.runAll()

	want := []string{
		"2026-12-26T09:00:00Z 2026-12-26T10:00:00Z",
		"2026-12-26T10:00:00Z 2026-12-26T11:00:00Z",
		"2026-12-26T11:00:00Z 2026-12-26T12:00:00Z",
	}
	if strings.Join(cf.windows, "|") != strings.Join(want, "|") {
		t.Errorf("windows %q", cf.windows)
	}
	if !strings.Contains(cf.queries[0], `OR:[{clientRequestPath_like:"/color/%"},{clientRequestPath_like:"/mono/%"}]`) {
		t.Errorf("query %s", cf.queries[0])
	}
	if len(spans) != 3 || !strings.HasPrefix(spans[0], "sum(increase(x[3600s]))@") {
		t.Errorf("spans %q", spans)
	}
	f.wantMetric(`birdcount_cloudflare_requests_total{project="icons",cache="hit",status="404"} 150`)
	f.wantMetric(`birdcount_served_total{project="icons",from="cache"} 1036`)
	f.wantMetric(`birdcount_served_total{project="icons",from="servers"} 515`)
	out := f.public()
	if out["icons_served"] != 1551.0 || out["version"] != 1.0 {
		t.Errorf("public %v", out)
	}
	if _, ok := out["stars"]; ok {
		t.Error("an unknown value must be left out")
	}

	f.runAll()
	if len(cf.windows) != 3 {
		t.Error("a closed window was counted twice")
	}
	f.reload()
	f.at = f.at.Add(5 * time.Minute)
	f.runAll()
	if got := cf.windows[len(cf.windows)-1]; len(cf.windows) != 4 || got != "2026-12-26T12:00:00Z 2026-12-26T12:05:00Z" {
		t.Errorf("after a restart: %q", cf.windows)
	}
}

func TestCloudflareFailureKeepsPosition(t *testing.T) {
	cfg := cdnConfig()
	cfg.Projects[0].Origin = nil
	f := newFixture(t, cfg)
	cf := &cloudflareStub{retention: 7 * 24 * time.Hour, rows: row("hit", 200, 10), fail: true}
	f.mux.Handle("/cf", cf)
	f.runAll()
	f.wantMetric(`birdcount_source_up{source="cloudflare",name="icons"} 0`)
	f.wantMetric(`birdcount_served_total{project="icons",from="cache"} 1000`)
	cf.fail = false
	f.at = f.at.Add(2 * time.Hour)
	f.runAll()
	f.wantMetric(`birdcount_source_up{source="cloudflare",name="icons"} 1`)
	f.wantMetric(`birdcount_served_total{project="icons",from="cache"} 1050`)
	f.wantMetric(`birdcount_missed_seconds_total{project="icons",source="cloudflare"} 0`)
}

func TestCloudflareRetentionGapIsReported(t *testing.T) {
	cfg := cdnConfig()
	cfg.Projects[0].Origin = nil
	f := newFixture(t, cfg)
	cf := &cloudflareStub{retention: 70 * time.Minute, rows: row("hit", 200, 1)}
	f.mux.Handle("/cf", cf)
	f.runAll()
	if cf.windows[0] != "2026-12-26T11:05:00Z 2026-12-26T12:00:00Z" {
		t.Errorf("windows %q", cf.windows)
	}
	f.wantMetric(`birdcount_missed_seconds_total{project="icons",source="cloudflare"} 7500`)
}

func TestOriginWaitsForDataThenSkips(t *testing.T) {
	cfg := cdnConfig()
	cfg.Projects[0].Cloudflare = nil
	f := newFixture(t, cfg)
	f.answer("/prom/api/v1/query", `{"data":{"resultType":"vector","result":[]}}`)
	f.runAll()
	if got := f.st.Projects["icons"].Origin; !got.Until.Equal(cfg.Projects[0].Origin.Since) || got.Missed != 0 {
		t.Errorf("must wait: %+v", got)
	}
	f.at = f.at.Add(25 * time.Hour)
	f.runAll()
	if got := f.st.Projects["icons"].Origin; got.Missed == 0 || got.Requests != 0 {
		t.Errorf("must skip old empty windows: %+v", got)
	}
}

func TestOriginRejectsManySeries(t *testing.T) {
	cfg := cdnConfig()
	cfg.Projects[0].Cloudflare = nil
	f := newFixture(t, cfg)
	f.answer("/prom/api/v1/query", `{"data":{"resultType":"vector","result":[{"value":[1,"1"]},{"value":[1,"2"]}]}}`)
	f.runAll()
	if f.sources[0].ok {
		t.Error("must fail")
	}
}

func TestGitHub(t *testing.T) {
	f := newFixture(t, &config{GitHubToken: "gh", Projects: []projectConfig{{Name: "icons", GitHub: "acme/icons"}}})
	f.answer("/gh/repos/acme/icons", `{"stargazers_count":195,"forks_count":3,"subscribers_count":2,"open_issues_count":4}`)
	assets := `[{"assets":[{"id":1,"name":"icons-linux","download_count":%d},{"id":2,"name":"SHA256SUMS","download_count":9},{"id":3,"name":"icons-linux.sigstore.json","download_count":9}]}]`
	downloads := 7
	f.answer("/gh/repos/acme/icons/releases/latest", `{"tag_name":"v1.0.0"}`)
	f.mux.HandleFunc("/gh/repos/acme/icons/releases", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprintf(w, assets, downloads) })
	views := `{"count":5,"uniques":4,"views":[{"timestamp":"2026-12-24T00:00:00Z","count":3},{"timestamp":"2026-12-25T00:00:00Z","count":2,"uniques":2},{"timestamp":"2026-12-26T00:00:00Z","count":0,"uniques":0}]}`
	f.mux.HandleFunc("/gh/repos/acme/icons/traffic/views", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, views) })
	f.answer("/gh/repos/acme/icons/traffic/clones", `{"count":1,"uniques":1,"clones":[{"timestamp":"2026-12-25T00:00:00Z","count":1}]}`)
	f.answer("/gh/repos/acme/icons/traffic/popular/referrers", `[{"referrer":"a\"b","count":6,"uniques":5}]`)
	f.answer("/gh/repos/acme/icons/traffic/popular/paths", `[{"path":"/acme/icons","count":8,"uniques":7},{"path":"/acme/icons/blob/main/docs/API.md","count":3,"uniques":2}]`)
	f.runAll()
	f.wantMetric(`birdcount_github_view_uniques_1d{project="icons"} 2`)
	f.wantMetric(`birdcount_github_path_views_14d{project="icons",path="/"} 8`)
	f.wantMetric(`birdcount_github_path_uniques_14d{project="icons",path="/blob/main/docs/API.md"} 2`)
	f.wantMetric(`birdcount_github_stars{project="icons"} 195`)
	f.wantMetric(`birdcount_downloads_total{project="icons",from="github_releases"} 7`)
	f.wantMetric(`birdcount_github_views_total{project="icons"} 5`)
	f.wantMetric(`birdcount_github_referrer_views_14d{project="icons",referrer="a\"b"} 6`)

	downloads = 1
	views = `{"count":9,"uniques":6,"views":[{"timestamp":"2026-12-25T00:00:00Z","count":4},{"timestamp":"2026-12-26T00:00:00Z","count":1}]}`
	f.reload()
	f.runAll()
	f.wantMetric(`birdcount_downloads_total{project="icons",from="github_releases"} 7`)
	f.wantMetric(`birdcount_github_views_total{project="icons"} 8`)

	f.at = f.at.AddDate(0, 0, 60)
	views = `{"count":1,"uniques":1,"views":[{"timestamp":"2027-02-24T00:00:00Z","count":1}]}`
	f.runAll()
	f.wantMetric(`birdcount_github_views_total{project="icons"} 9`)
	if days := f.st.Projects["icons"].Traffic.Views.Days; len(days) != 1 {
		t.Errorf("old days are kept: %v", days)
	}
}

func TestReleasePages(t *testing.T) {
	f := newFixture(t, &config{Projects: []projectConfig{{Name: "icons", GitHub: "acme/icons"}}})
	if len(f.sources) != 2 {
		t.Fatalf("traffic needs a token, got %d sources", len(f.sources))
	}
	f.answer("/gh/repos/acme/icons", `{}`)
	f.answer("/gh/repos/acme/icons/releases/latest", `{"tag_name":"v1.0.0"}`)
	f.mux.HandleFunc("/gh/repos/acme/icons/releases", func(w http.ResponseWriter, r *http.Request) {
		count, start := 100, 0
		if r.FormValue("page") == "2" {
			count, start = 1, 100
		}
		items := make([]string, count)
		for i := range items {
			items[i] = fmt.Sprintf(`{"assets":[{"id":%d,"name":"x","download_count":1}]}`, start+i)
		}
		_, _ = io.WriteString(w, "["+strings.Join(items, ",")+"]")
	})
	f.runAll()
	f.wantMetric(`birdcount_downloads_total{project="icons",from="github_releases"} 101`)
}

func TestRegistries(t *testing.T) {
	f := newFixture(t, &config{Projects: []projectConfig{{Name: "icons", NPM: "@acme/icons", Crates: "icons", Docker: "acme/icons"}}})
	var ranges []string
	yesterday := 0
	f.mux.HandleFunc("/npm/downloads/range/{range}/@acme/icons", func(w http.ResponseWriter, r *http.Request) {
		ranges = append(ranges, r.PathValue("range"))
		days := `{"day":"2026-12-25","downloads":` + fmt.Sprint(yesterday) + `}`
		if len(ranges) == 1 {
			days += `,{"day":"2015-02-01","downloads":40}`
		}
		_, _ = io.WriteString(w, `{"downloads":[`+days+`]}`)
	})
	pulls := 90
	f.answer("/crates/api/v1/crates/icons", `{"crate":{"downloads":87}}`)
	f.mux.HandleFunc("/docker/v2/repositories/acme/icons/", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprintf(w, `{"pull_count":%d}`, pulls) })
	f.runAll()
	if ranges[0] != "2015-01-10:2016-01-09" || !strings.HasSuffix(ranges[len(ranges)-1], ":2026-12-26") {
		t.Errorf("ranges %q", ranges)
	}
	f.wantMetric(`birdcount_downloads_total{project="icons",from="npm"} 40`)
	f.wantMetric(`birdcount_downloads_total{project="icons",from="crates"} 87`)

	first := len(ranges)
	yesterday, pulls = 6, 12
	f.reload()
	f.runAll()
	if len(ranges) != first+1 || ranges[first] != "2026-11-26:2026-12-26" {
		t.Errorf("ranges %q", ranges[first:])
	}
	f.wantMetric(`birdcount_downloads_total{project="icons",from="npm"} 46`)
	f.wantMetric(`birdcount_downloads_total{project="icons",from="docker"} 90`)
}

func TestSponsors(t *testing.T) {
	f := newFixture(t, &config{GitHubToken: "gh", Sponsors: []sponsorConfig{{Name: "acme", GitHub: "acme"}}})
	denied := false
	f.mux.HandleFunc("/gh/graphql", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string
			Variables map[string]string
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		owner := ""
		switch {
		case strings.Contains(body.Query, "sponsorshipsAsMaintainer") && body.Variables["after"] == "":
			owner = `{"sponsorshipsAsMaintainer":{"nodes":[{"isOneTimePayment":false},{"isOneTimePayment":true}],"pageInfo":{"hasNextPage":true,"endCursor":"c1"}}}`
		case strings.Contains(body.Query, "sponsorshipsAsMaintainer"):
			owner = `{"sponsorshipsAsMaintainer":{"nodes":[{"isOneTimePayment":false}],"pageInfo":{"hasNextPage":false}}}`
		case denied:
			_, _ = io.WriteString(w, `{"data":{"repositoryOwner":null},"errors":[{"message":"not allowed"}]}`)
			return
		case strings.Contains(body.Query, "monthlyEstimated"):
			owner = `{"monthlyEstimatedSponsorsIncomeInCents":1250,"estimatedNextSponsorsPayoutInCents":900}`
		case strings.Contains(body.Query, "lifetimeReceived"):
			owner = `{"lifetimeReceivedSponsorshipValues":{"nodes":[{"amountInCents":5000}],"pageInfo":{"hasNextPage":false}}}`
		default:
			owner = `{"NEW_SPONSORSHIP":{"totalCount":4},"CANCELLED_SPONSORSHIP":{"totalCount":1},"TIER_CHANGE":{"totalCount":0},"REFUND":{"totalCount":0}}`
		}
		_, _ = io.WriteString(w, `{"data":{"repositoryOwner":{"hasSponsorsListing":true,`+owner[1:]+`}}`)
	})
	denied = true
	f.runAll()
	f.wantMetric(`birdcount_sponsors{account="acme",kind="recurring"} 2`)
	f.wantMetric(`birdcount_source_up{source="sponsors_income",name="acme"} 0`)
	f.wantNoMetric("birdcount_sponsors_monthly_income_usd")
	denied = false
	f.runAll()
	f.wantMetric(`birdcount_sponsors{account="acme",kind="one_time"} 1`)
	f.wantMetric(`birdcount_sponsors_monthly_income_usd{account="acme"} 12.5`)
	f.wantMetric(`birdcount_sponsors_lifetime_usd{account="acme"} 50`)
	f.wantMetric(`birdcount_sponsor_events_total{account="acme",event="new_sponsorship"} 4`)
}

func TestAccountWithoutSponsorsProfile(t *testing.T) {
	f := newFixture(t, &config{GitHubToken: "gh", Sponsors: []sponsorConfig{{Name: "acme", GitHub: "acme"}}})
	f.answer("/gh/graphql", `{"data":{"repositoryOwner":{"hasSponsorsListing":false,"sponsorshipsAsMaintainer":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}`)
	f.runAll()
	f.wantMetric(`birdcount_source_up{source="sponsors",name="acme"} 0`)
	f.wantNoMetric("birdcount_sponsors{")
	f.wantNoMetric("birdcount_sponsor_events_total")
}

func TestHandlersAreSeparate(t *testing.T) {
	f := newFixture(t, cdnConfig())
	f.publish()
	for _, tc := range []struct {
		handler http.Handler
		path    string
		code    int
	}{
		{f.publicHandler(), "/metrics", 404},
		{f.publicHandler(), "/icons", 404},
		{f.publicHandler(), "/other/stats.json", 404},
		{f.publicHandler(), "/icons/stats.json", 200},
		{f.internalHandler(), "/metrics", 200},
		{f.internalHandler(), "/icons/stats.json", 404},
	} {
		res := httptest.NewRecorder()
		tc.handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if res.Code != tc.code {
			t.Errorf("%s: %d, want %d", tc.path, res.Code, tc.code)
		}
	}
}

func TestDamagedStateStopsTheStart(t *testing.T) {
	for _, content := range []string{"{", `{"version":2}`} {
		if _, err := loadState(write(t, "state.json", content)); err == nil {
			t.Errorf("%q was accepted", content)
		}
	}
}

func TestFailedSaveFreezesMetrics(t *testing.T) {
	f := newFixture(t, &config{Projects: []projectConfig{{Name: "icons", Docker: "acme/icons"}}})
	pulls := 5
	f.mux.HandleFunc("/docker/v2/repositories/acme/icons/", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprintf(w, `{"pull_count":%d}`, pulls) })
	f.runAll()
	dir := filepath.Dir(f.cfg.State)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	pulls = 9
	f.runAll()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f.wantMetric(`birdcount_downloads_total{project="icons",from="docker"} 5`)
	f.runAll()
	f.wantMetric(`birdcount_downloads_total{project="icons",from="docker"} 9`)
}

func TestTrafficSurvivesMissingDetails(t *testing.T) {
	f := newFixture(t, &config{GitHubToken: "gh", Projects: []projectConfig{{Name: "icons", GitHub: "acme/icons"}}})
	f.answer("/gh/repos/acme/icons/traffic/views", `{"views":[{"timestamp":"2026-12-25T00:00:00Z","count":4}]}`)
	f.answer("/gh/repos/acme/icons/traffic/clones", `{}`)
	f.runAll()
	f.wantMetric(`birdcount_github_views_total{project="icons"} 4`)
	f.wantMetric(`birdcount_source_up{source="github_traffic",name="icons"} 0`)
}

func TestOriginRejectsPartialAnswer(t *testing.T) {
	cfg := cdnConfig()
	cfg.Projects[0].Cloudflare = nil
	f := newFixture(t, cfg)
	f.answer("/prom/api/v1/query", `{"isPartial":true,"data":{"resultType":"vector","result":[{"value":[1,"1"]}]}}`)
	f.runAll()
	if got := f.st.Projects["icons"].Origin; got.Requests != 0 || !got.Until.Equal(cfg.Projects[0].Origin.Since) {
		t.Errorf("counted: %+v", got)
	}
}

func TestClicksDoNotWaitForAllSources(t *testing.T) {
	f := newFixture(t, &config{
		PublicListen: ":0",
		Projects:     []projectConfig{{Name: "a", Docker: "acme/a", Links: []linkConfig{{Name: "go", URL: "https://a.test"}}}, {Name: "b", Docker: "acme/b"}},
	})
	ctx, cancel := context.WithCancel(context.Background())
	f.mux.HandleFunc("/docker/v2/repositories/acme/a/", func(w http.ResponseWriter, _ *http.Request) {
		f.click(http.MethodGet, "/a/go/go", browser)
		f.at = f.at.Add(2 * time.Minute)
		_, _ = io.WriteString(w, `{"pull_count":1}`)
	})
	f.mux.HandleFunc("/docker/v2/repositories/acme/b/", func(w http.ResponseWriter, _ *http.Request) {
		f.wantMetric(`birdcount_link_clicks_total{project="a",link="go",client="browser"} 1`)
		cancel()
	})
	f.loop(ctx)
}
