package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"
)

const cardFile = "project.yaml"

var colorRE = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

type themed struct {
	Light string `yaml:"light" json:"light"`
	Dark  string `yaml:"dark" json:"dark"`
}

type card struct {
	Title       string   `yaml:"title"`
	Description string   `yaml:"description"`
	URL         string   `yaml:"url"`
	Accent      themed   `yaml:"accent"`
	Glow        []string `yaml:"glow"`
}

func parseCard(data []byte) (*card, error) {
	c := &card{}
	if err := yaml.Load(data, c, yaml.WithKnownFields()); err != nil {
		return nil, err
	}
	var errs []error
	for _, text := range []struct {
		name, value string
		most        int
	}{{"title", c.Title, 60}, {"description", c.Description, 200}} {
		if n := utf8.RuneCountInString(text.value); n == 0 || n > text.most || strings.ContainsAny(text.value, "\r\n") {
			errs = append(errs, fmt.Errorf("%s: must be one line of 1 to %d characters", text.name, text.most))
		}
	}
	if c.URL != "" && !plainURL(c.URL) {
		errs = append(errs, errors.New("url: must be an http or https address"))
	}
	if len(c.Glow) > 3 {
		errs = append(errs, errors.New("glow: at most 3 colours"))
	}
	for _, color := range append([]string{c.Accent.Light, c.Accent.Dark}, c.Glow...) {
		if !colorRE.MatchString(color) {
			errs = append(errs, fmt.Errorf("accent, glow: %q must look like #ff6b4a", color))
		}
	}
	return c, errors.Join(errs...)
}

type cardJSON struct {
	Name        string           `json:"name"`
	Title       string           `json:"title"`
	Description string           `json:"description"`
	URL         string           `json:"url,omitempty"`
	Repository  string           `json:"repository,omitempty"`
	Icon        *themed          `json:"icon,omitempty"`
	Accent      themed           `json:"accent"`
	Glow        []string         `json:"glow"`
	Numbers     map[string]int64 `json:"numbers"`
}

func (c *collector) renderCards() []byte {
	out := struct {
		Version  int        `json:"version"`
		Projects []cardJSON `json:"projects"`
	}{1, []cardJSON{}}
	for _, p := range c.cfg.Projects {
		known := c.cards[p.Name]
		if known == nil {
			continue
		}
		item := cardJSON{
			Name: p.Name, Title: known.Title, Description: known.Description, URL: known.URL,
			Accent: known.Accent, Glow: append([]string{}, known.Glow...), Numbers: c.publicCounts(p),
		}
		if p.GitHub != "" {
			item.Repository = "https://github.com/" + p.GitHub
		}
		if item.URL == "" {
			item.URL = item.Repository
		}
		if _, ok := c.images.get(p.Name + "/icon"); ok {
			icon := p.Name + "/icon.svg"
			item.Icon = &themed{icon, icon}
			if _, ok := c.images.get(p.Name + "/icon-dark"); ok {
				item.Icon.Dark = p.Name + "/icon-dark.svg"
			}
		}
		out.Projects = append(out.Projects, item)
	}
	data, err := json.Marshal(out)
	if err != nil {
		panic(err)
	}
	return append(data, '\n')
}

func (c *collector) serveCards(w http.ResponseWriter, _ *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "public, max-age=300, stale-while-revalidate=86400, stale-if-error=604800")
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(c.page.Load().cards)
}
