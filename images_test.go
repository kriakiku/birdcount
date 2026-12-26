package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSubstitute(t *testing.T) {
	values := map[string]int64{"stars": 195, "served": 1234567, "k": 1290, "big": 473884}
	allowed := map[string]string{"stars": "", "served": "", "k": "", "big": "", "later": ""}
	texts := map[string]string{"today:day": "26", "release": "", "release:major": "160"}
	for text, want := range map[string]string{
		"{{stars}} stars": "195 stars", "{{ served }}": "1,234,567", "{{served:plain}}": "1234567",
		"{{served:short}}": "1.2M", "{{k:short}}": "1.2k", "{{big:short}}": "473k", "{{stars:short}}": "195",
		"{{today:day}}": "26", "{{release:major}}": "160",
	} {
		if got, err := substitute(text, values, allowed, texts); err != nil || got != want {
			t.Errorf("%s: %q %v", text, got, err)
		}
	}
	for text, want := range map[string]string{"{{income}}": "not listed", "{{later}}": "not known", "{{stars:odd}}": "unknown format", "{{today:year}}": "unknown format", "{{release}}": "not known"} {
		if _, err := substitute(text, values, allowed, texts); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestTemplateChecks(t *testing.T) {
	for body, want := range map[string]string{
		`<svg width="10"/>`:                                                            "height",
		`<svg width="9000" height="10"/>`:                                              "width",
		`<svg width="NaN" height="10"/>`:                                               "width",
		`<svg width="10" height="10"><image href="/etc/x.png"/></svg>`:                 "embedded",
		`<svg width="10" height="10"><image xlink:href="https://a.test/x.png"/></svg>`: "embedded",
	} {
		root, err := parseSVG([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if err := root.check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", body, err)
		}
	}
	for _, body := range []string{"", "<svg>", "<html/>", "<svg/><svg/>", "<svg></g></svg>"} {
		if _, err := parseSVG([]byte(body)); err == nil {
			t.Errorf("%q was accepted", body)
		}
	}
}

func arranged(t *testing.T, body string, boxes map[string]box) string {
	t.Helper()
	root, err := parseSVG([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := root.rows()
	if err != nil {
		t.Fatal(err)
	}
	root.arrange(rows, boxes)
	return string(root.bytes())
}

func TestRowMovesNeighbours(t *testing.T) {
	boxes := map[string]box{"birdcount-0": {10, 100}, "birdcount-1": {50, 20}, "birdcount-2": {90, 30}}
	got := arranged(t, `<svg><g data-row="8"><a/><b/><c/></g></svg>`, boxes)
	want := `<svg><g><g id="birdcount-0"><a/></g><g id="birdcount-1" transform="translate(68.000 0)"><b/></g><g id="birdcount-2" transform="translate(56.000 0)"><c/></g></g></svg>`
	if got != want {
		t.Errorf("start:\n%s\n%s", got, want)
	}
	got = arranged(t, `<svg><g data-row="0" data-x="300" data-align="middle"><a/></g><g data-row="0" data-x="300" data-align="end"><b/></g></svg>`, boxes)
	if !strings.Contains(got, `translate(240.000 0)"><a/>`) || !strings.Contains(got, `translate(230.000 0)"><b/>`) {
		t.Errorf("anchor: %s", got)
	}
	got = arranged(t, `<svg><g data-row="20"><g data-row="5"><a/><b/></g><c/></g></svg>`, map[string]box{
		"birdcount-0": {0, 110}, "birdcount-1": {500, 7}, "birdcount-2": {100, 10}, "birdcount-3": {0, 50},
	})
	if !strings.Contains(got, `translate(115.000 0)"><b/>`) || !strings.Contains(got, `translate(-315.000 0)"><c/>`) {
		t.Errorf("nested: %s", got)
	}
}

const testTemplate = `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="100" aria-label="{{stars}} stars">
<g data-row="10"><text x="10" y="50" font-size="20">{{stars}}</text><rect x="0" y="40" width="10" height="10" fill="#ff0000"/></g>
<rect data-if="forks" width="400" height="100" fill="#00ff00"/></svg>`

func imageFixture(t *testing.T, im *imagesConfig) *fixture {
	t.Helper()
	if err := haveTools(); err != nil {
		t.Skip(err)
	}
	f := newFixture(t, &config{PublicListen: ":0", Projects: []projectConfig{{
		Name: "icons", GitHub: "acme/icons", Images: im, Public: map[string]string{"stars": "stars", "forks": "forks"},
	}}})
	f.answer("/gh/repos/acme/icons", `{"stargazers_count":195}`)
	f.answer("/gh/repos/acme/icons/releases", `[]`)
	return f
}

func (f *fixture) image(path string) *httptest.ResponseRecorder {
	res := httptest.NewRecorder()
	f.publicHandler().ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
	return res
}

func redAt(t *testing.T, data []byte) int {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for x := range img.Bounds().Dx() {
		if r, g, _, a := img.At(x, 45).RGBA(); a == 0xffff && r == 0xffff && g == 0 {
			return x
		}
	}
	return -1
}

func TestImageFollowsNumbers(t *testing.T) {
	dir := filepath.Dir(write(t, "og.svg", testTemplate))
	f := imageFixture(t, &imagesConfig{Dir: dir})
	pictures := f.sources[slices.IndexFunc(f.sources, func(s *source) bool { return s.kind == "images" })]
	f.collect(t.Context(), pictures)
	if res := f.image("/icons/og.png"); res.Code != http.StatusNotFound {
		t.Errorf("rendered before the numbers are known: %d", res.Code)
	}
	f.runAll()
	first := f.image("/icons/og.png")
	at := redAt(t, first.Body.Bytes())
	if first.Code != http.StatusOK || first.Header().Get("Content-Type") != "image/png" || at < 20 {
		t.Fatalf("%d %v, red at %d", first.Code, first.Header(), at)
	}
	f.st.Projects["icons"].Repo.Stars = 1234567
	f.collect(t.Context(), pictures)
	if moved := redAt(t, f.image("/icons/og.png").Body.Bytes()); moved < at+30 {
		t.Errorf("the neighbour did not move: %d then %d", at, moved)
	}
	svg := f.image("/icons/og.svg")
	if svg.Header().Get("Content-Security-Policy") == "" || strings.Contains(svg.Body.String(), "<text") {
		t.Errorf("text must be outlined: %s", svg.Body)
	}
	for _, path := range []string{"/icons/og.gif", "/icons/none.png", "/other/og.png"} {
		if res := f.image(path); res.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, res.Code)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "og.svg"), []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.collect(t.Context(), pictures)
	if res := f.image("/icons/og.png"); res.Code != http.StatusOK || pictures.ok {
		t.Error("a broken template must keep the last picture and be reported")
	}
}

func TestImagesFromRepository(t *testing.T) {
	f := imageFixture(t, &imagesConfig{Repo: ".birdcount"})
	files := map[string]string{"og.svg": "a1", "../evil.svg": "e", "notes.md": "n"}
	reads := 0
	f.mux.HandleFunc("/gh/repos/acme/icons/contents/.birdcount", func(w http.ResponseWriter, _ *http.Request) {
		var list []map[string]any
		for name, sha := range files {
			list = append(list, map[string]any{"name": name, "type": "file", "sha": sha, "size": 10})
		}
		_ = json.NewEncoder(w).Encode(list)
	})
	f.mux.HandleFunc("/gh/repos/acme/icons/contents/.birdcount/og.svg", func(w http.ResponseWriter, r *http.Request) {
		reads++
		if !strings.Contains(r.Header.Get("Accept"), "raw") {
			t.Error("the raw file must be asked for")
		}
		_, _ = w.Write([]byte(testTemplate))
	})
	f.runAll()
	f.runAll()
	if res := f.image("/icons/og.png"); res.Code != http.StatusOK || reads != 1 {
		t.Fatalf("%d after %d reads", res.Code, reads)
	}
	f.reload()
	f.collect(t.Context(), f.sources[slices.IndexFunc(f.sources, func(s *source) bool { return s.kind == "images" })])
	if res := f.image("/icons/og.png"); res.Code != http.StatusOK {
		t.Error("a restart must work without the repository")
	}
	delete(files, "og.svg")
	f.runAll()
	if res := f.image("/icons/og.png"); res.Code != http.StatusNotFound {
		t.Error("a removed template must disappear")
	}
}

func TestEmbeddedImageIsAllowed(t *testing.T) {
	href := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("x"))
	root, err := parseSVG([]byte(`<svg width="1" height="1"><image href="` + href + `"/><use href="#a"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if err := root.check(); err != nil {
		t.Error(err)
	}
}

func TestPictureFollowsDateAndRelease(t *testing.T) {
	const template = `<svg xmlns="http://www.w3.org/2000/svg" width="80" height="80" aria-label="{{today:weekday}} {{today:day}} {{release:major}}"><text y="40">{{release}}</text></svg>`
	f := imageFixture(t, &imagesConfig{Dir: filepath.Dir(write(t, "icon.svg", template))})
	f.answer("/gh/repos/acme/chrome/releases", `[{"tag_name":"161.0.1","prerelease":true,"assets":[]},{"tag_name":"v160.0.2","assets":[]}]`)
	f.answer("/gh/repos/acme/chrome/releases/latest", `{"tag_name":"v160.0.2"}`)
	p := f.cfg.Projects[0]
	p.GitHub = "acme/chrome"
	if err := f.runReleases(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	texts := f.texts(p)
	if texts["release"] != "v160.0.2" || texts["release:major"] != "160" {
		t.Errorf("%v", texts)
	}
	if err := f.runImages(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	before, _ := f.images.get("icons/icon")
	now := f.now()
	f.now = func() time.Time { return now.AddDate(0, 0, 1) }
	if err := f.runImages(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	if after, _ := f.images.get("icons/icon"); before.key == "" || after.key == before.key {
		t.Error("the picture must be drawn again on the next day")
	}
}
