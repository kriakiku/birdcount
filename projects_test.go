package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const testCard = `title: Icons
description: Every icon in one place
accent: {light: "#b3401f", dark: "#ff6b4a"}
glow: ["#fb7185"]
`

const testIcon = `<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><rect width="8" height="8" fill="#ff0000"/></svg>`

func TestCardChecks(t *testing.T) {
	if _, err := parseCard([]byte(testCard)); err != nil {
		t.Fatal(err)
	}
	for change, want := range map[[2]string]string{
		{"title: Icons", "title: ''"}:                                "title",
		{"title: Icons", "title: " + strings.Repeat("x", 61)}:        "title",
		{"title: Icons", "title: Icons\nowner: me"}:                  "owner",
		{"title: Icons", "title: Icons\nurl: 'javascript:alert(1)'"}: "url",
		{"#ff6b4a", "red"}:                                           "#ff6b4a",
		{`["#fb7185"]`, `["#fb7185;x"]`}:                             "#ff6b4a",
		{`["#fb7185"]`, `["#000000","#000000","#000000","#000000"]`}: "glow",
	} {
		if _, err := parseCard([]byte(strings.Replace(testCard, change[0], change[1], 1))); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", change[1], err)
		}
	}
}

func (f *fixture) cardList(t *testing.T) []cardJSON {
	t.Helper()
	res := f.image("/projects.json")
	var out struct{ Projects []cardJSON }
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil || res.Code != http.StatusOK {
		t.Fatalf("%d %v: %s", res.Code, err, res.Body)
	}
	return out.Projects
}

func TestProjectList(t *testing.T) {
	dir := filepath.Dir(write(t, cardFile, testCard))
	put := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("icon.svg", testIcon)
	f := imageFixture(t, &imagesConfig{Dir: dir})
	pictures := f.sources[slices.IndexFunc(f.sources, func(s *source) bool { return s.kind == "images" })]
	f.runAll()
	list := f.cardList(t)
	if len(list) != 1 {
		t.Fatalf("%+v", list)
	}
	got := list[0]
	if got.Name != "icons" || got.Title != "Icons" || got.URL != "https://github.com/acme/icons" || got.Numbers["stars"] != 195 ||
		got.Accent.Dark != "#ff6b4a" || got.Icon == nil || got.Icon.Dark != "icons/icon.svg" {
		t.Errorf("%+v", got)
	}
	if res := f.image("/" + got.Icon.Light); res.Code != http.StatusOK {
		t.Errorf("icon: %d", res.Code)
	}

	put("icon-dark.svg", testIcon)
	put(cardFile, "title: broken")
	f.collect(t.Context(), pictures)
	if list = f.cardList(t); pictures.ok || len(list) != 1 || list[0].Title != "Icons" || list[0].Icon.Dark != "icons/icon-dark.svg" {
		t.Errorf("a broken file must keep the last card and be reported: %+v", list)
	}
	if err := os.Remove(filepath.Join(dir, cardFile)); err != nil {
		t.Fatal(err)
	}
	f.collect(t.Context(), pictures)
	if list = f.cardList(t); len(list) != 0 {
		t.Errorf("a removed file must remove the card: %+v", list)
	}
}

func TestCardFromRepository(t *testing.T) {
	f := imageFixture(t, &imagesConfig{Repo: ".birdcount"})
	f.answer("/gh/repos/acme/icons/contents/.birdcount", `[{"name":"project.yaml","type":"file","sha":"c1","size":10}]`)
	f.answer("/gh/repos/acme/icons/contents/.birdcount/project.yaml", testCard)
	f.runAll()
	if list := f.cardList(t); len(list) != 1 || list[0].Icon != nil {
		t.Errorf("%+v", list)
	}
}
