package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const browser = "Mozilla/5.0 (Macintosh) Firefox/140.0"

func linkFixture(t *testing.T) *fixture {
	return newFixture(t, &config{PublicListen: ":0", Projects: []projectConfig{{Name: "icons", Links: []linkConfig{{
		Name:   "sponsor",
		URL:    "https://github.com/sponsors/acme?frequency=recurring",
		Params: map[string]string{"metadata_campaign": "icons", "metadata_source": "direct"},
		Count:  map[string][]string{"metadata_source": {"direct", "readme", "site"}},
	}}}}})
}

func (f *fixture) click(method, target, agent string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	req.Header.Set("User-Agent", agent)
	res := httptest.NewRecorder()
	f.publicHandler().ServeHTTP(res, req)
	return res
}

func TestLinkMergesParameters(t *testing.T) {
	f := linkFixture(t)
	for query, want := range map[string]string{
		"":                                               "frequency=recurring&metadata_campaign=icons&metadata_source=direct",
		"?metadata_source=readme&utm_medium=x":           "frequency=recurring&metadata_campaign=icons&metadata_source=readme&utm_medium=x",
		"?frequency=one-time&next=//evil.test":           "frequency=recurring&metadata_campaign=icons&metadata_source=direct",
		"?metadata_source=not%20valid":                   "frequency=recurring&metadata_campaign=icons&metadata_source=direct",
		"?utm_source=a%0d%0aX-Evil:1%26b=c":              "frequency=recurring&metadata_campaign=icons&metadata_source=direct&utm_source=a%0D%0AX-Evil%3A1%26b%3Dc",
		"?utm_source=" + strings.Repeat("a", valueMax+1): "frequency=recurring&metadata_campaign=icons&metadata_source=direct",
	} {
		res := f.click(http.MethodGet, "/icons/go/sponsor"+query, browser)
		if got := res.Header().Get("Location"); res.Code != http.StatusFound || got != "https://github.com/sponsors/acme?"+want {
			t.Errorf("%q: %d %s", query, res.Code, got)
		}
		if res.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%q: a redirect must not be cached", query)
		}
	}
	if res := f.click(http.MethodGet, "/icons/go/unknown", browser); res.Code != http.StatusNotFound {
		t.Errorf("unknown link: %d", res.Code)
	}
}

func TestLinkClicksAreCounted(t *testing.T) {
	f := linkFixture(t)
	f.publish()
	f.wantMetric(`birdcount_link_clicks_total{project="icons",link="sponsor",client="browser"} 0`)
	f.wantMetric(`birdcount_link_param_clicks_total{project="icons",link="sponsor",param="metadata_source",value="readme"} 0`)

	f.click(http.MethodGet, "/icons/go/sponsor", browser)
	f.click(http.MethodGet, "/icons/go/sponsor?metadata_source=readme", browser)
	f.click(http.MethodGet, "/icons/go/sponsor?metadata_source=junk", browser)
	f.click(http.MethodHead, "/icons/go/sponsor", browser)
	f.click(http.MethodGet, "/icons/go/sponsor?metadata_source=readme", "Googlebot/2.1")
	f.click(http.MethodGet, "/icons/go/sponsor", "")
	f.runAll()
	f.runAll()
	f.reload()
	f.wantMetric(`birdcount_link_clicks_total{project="icons",link="sponsor",client="browser"} 3`)
	f.wantMetric(`birdcount_link_clicks_total{project="icons",link="sponsor",client="automated"} 2`)
	f.wantMetric(`birdcount_link_param_clicks_total{project="icons",link="sponsor",param="metadata_source",value="direct"} 1`)
	f.wantMetric(`birdcount_link_param_clicks_total{project="icons",link="sponsor",param="metadata_source",value="readme"} 1`)
	f.wantMetric(`birdcount_link_param_clicks_total{project="icons",link="sponsor",param="metadata_source",value="other"} 1`)
	f.wantNoMetric("junk")
}

func TestLinkPassList(t *testing.T) {
	l := linkConfig{URL: "https://a.test/", Pass: []string{"ref"}}
	if got, _ := l.resolve(url.Values{"ref": {"x"}, "utm_source": {"y"}}); got != "https://a.test/?ref=x" {
		t.Error(got)
	}
	l.Pass = []string{}
	if got, _ := l.resolve(url.Values{"utm_source": {"y"}}); got != "https://a.test/" {
		t.Error(got)
	}
}

func TestLinkConfig(t *testing.T) {
	cfg, err := loadConfig("", []string{
		"BIRDCOUNT_PUBLIC_LISTEN=:9101",
		"BIRDCOUNT_PROJECTS__0__NAME=icons",
		"BIRDCOUNT_PROJECTS__0__LINKS__0__NAME=sponsor",
		"BIRDCOUNT_PROJECTS__0__LINKS__0__URL=https://github.com/sponsors/acme",
		"BIRDCOUNT_PROJECTS__0__LINKS__0__PARAMS__METADATA_CAMPAIGN=2026",
		"BIRDCOUNT_PROJECTS__0__LINKS__0__COUNT__METADATA_SOURCE__0=readme",
	})
	if err != nil {
		t.Fatal(err)
	}
	if l := cfg.Projects[0].Links[0]; l.Params["metadata_campaign"] != "2026" || l.Count["metadata_source"][0] != "readme" {
		t.Errorf("%+v", l)
	}
	for body, want := range map[string]string{
		"projects: [{name: p, links: [{name: a, url: 'https://a.test'}]}]":                                                        "public_listen",
		"public_listen: ':1'\nprojects: [{name: p, links: [{name: a, url: 'javascript:alert(1)'}]}]":                              "https address",
		"public_listen: ':1'\nprojects: [{name: p, links: [{name: a, url: 'https://a.test'}, {name: a, url: 'https://b.test'}]}]": "used twice",
		"public_listen: ':1'\nprojects: [{name: p, links: [{name: a, url: 'https://a.test', params: {metadata_x: 'a b'}}]}]":      "metadata_x",
		"public_listen: ':1'\nprojects: [{name: p, links: [{name: a, url: 'https://a.test', count: {ref: [x]}}]}]":                "never set",
		"public_listen: ':1'\nprojects: [{name: p, links: [{name: a, url: 'https://a.test', count: {utm_source: [other]}}]}]":     "reserved",
		"public_listen: ':1'\nprojects: [{name: p, links: [{name: a, url: 'https://a.test', count: {utm_source: [x, x]}}]}]":      "used twice",
		"public_listen: ':1'\nprojects: [{name: p, links: [{name: a, url: 'https://a.test', pass: ['*']}]}]":                      "pass",
		"public_listen: ':1'\nprojects: [{name: p, links: [{name: a, url: 'https://a.test/?a=1;b=2'}]}]":                          "https address",
	} {
		if _, err := loadConfig(write(t, "c.yaml", body), nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", body, err)
		}
	}
}

func TestParameterCaseInVariables(t *testing.T) {
	file := "public_listen: ':1'\nprojects: [{name: p, links: [{name: a, url: 'https://a.test', params: {customerId: 1}}]}]"
	cfg, err := loadConfig(write(t, "c.yaml", file), []string{"BIRDCOUNT_PROJECTS__0__LINKS__0__PARAMS__customerId=42"})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := cfg.Projects[0].Links[0].resolve(nil); got != "https://a.test?customerId=42" {
		t.Error(got)
	}
}
