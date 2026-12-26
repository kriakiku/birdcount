package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

func (c *collector) runRepo(ctx context.Context, p projectConfig) error {
	var out struct {
		Stars      int64 `json:"stargazers_count"`
		Forks      int64 `json:"forks_count"`
		Watchers   int64 `json:"subscribers_count"`
		OpenIssues int64 `json:"open_issues_count"`
	}
	if err := c.api.get(ctx, c.api.github+"/repos/"+p.GitHub, c.cfg.github(p.GitHubTokenFile), &out); err != nil {
		return err
	}
	c.st.project(p.Name).Repo = &repoState{out.Stars, out.Forks, out.Watchers, out.OpenIssues}
	return nil
}

func (c *collector) runReleases(ctx context.Context, p projectConfig) error {
	const size = 100
	found := map[string]int64{}
	stable := false
	for number := 1; ; number++ {
		var releases []struct {
			Draft      bool `json:"draft"`
			Prerelease bool `json:"prerelease"`
			Assets     []struct {
				ID        int64  `json:"id"`
				Name      string `json:"name"`
				Downloads int64  `json:"download_count"`
			} `json:"assets"`
		}
		address := fmt.Sprintf("%s/repos/%s/releases?per_page=%d&page=%d", c.api.github, p.GitHub, size, number)
		if err := c.api.get(ctx, address, c.cfg.github(p.GitHubTokenFile), &releases); err != nil {
			return err
		}
		for _, r := range releases {
			stable = stable || !r.Draft && !r.Prerelease
			for _, a := range r.Assets {
				if !sideFile(a.Name) {
					found[strconv.FormatInt(a.ID, 10)] = a.Downloads
				}
			}
		}
		if len(releases) < size {
			break
		}
	}
	ps := c.st.project(p.Name)
	if ps.Releases == nil {
		ps.Releases = map[string]int64{}
	}
	for id, count := range found {
		ps.Releases[id] = max(ps.Releases[id], count)
	}
	var latest struct {
		Tag string `json:"tag_name"`
	}
	if stable {
		if err := c.api.get(ctx, c.api.github+"/repos/"+p.GitHub+"/releases/latest", c.cfg.github(p.GitHubTokenFile), &latest); err != nil {
			return err
		}
	}
	ps.Latest = latest.Tag
	return nil
}

func sideFile(name string) bool {
	name = strings.ToLower(name)
	if strings.HasPrefix(name, "sha256sums") || strings.HasPrefix(name, "checksums") {
		return true
	}
	for _, end := range []string{".sha256", ".sha512", ".md5", ".sig", ".asc", ".minisig", ".sigstore", ".sigstore.json", ".intoto.jsonl", ".sbom.json"} {
		if strings.HasSuffix(name, end) {
			return true
		}
	}
	return false
}

type trafficAnswer struct {
	Uniques int64        `json:"uniques"`
	Views   []trafficDay `json:"views"`
	Clones  []trafficDay `json:"clones"`
}

type trafficDay struct {
	Day     time.Time `json:"timestamp"`
	Count   int64     `json:"count"`
	Uniques int64     `json:"uniques"`
}

func lastFullDay(days []trafficDay, now time.Time) int64 {
	today := now.UTC().Truncate(24 * time.Hour)
	var last trafficDay
	for _, d := range days {
		if d.Day.Before(today) && d.Day.After(last.Day) {
			last = d
		}
	}
	return last.Uniques
}

func (c *collector) runTraffic(ctx context.Context, p projectConfig) error {
	base, auth := c.api.github+"/repos/"+p.GitHub+"/traffic", c.cfg.github(p.GitHubTokenFile)
	var views, clones trafficAnswer
	var referrers []referrer
	var paths []popularPath
	if err := c.api.get(ctx, base+"/views", auth, &views); err != nil {
		return err
	}
	if err := c.api.get(ctx, base+"/clones", auth, &clones); err != nil {
		return err
	}
	ps := c.st.project(p.Name)
	if ps.Traffic == nil {
		ps.Traffic = &trafficState{}
	}
	t := ps.Traffic
	t.ViewUniques, t.CloneUniques = views.Uniques, clones.Uniques
	t.ViewUniquesDay, t.CloneUniquesDay = lastFullDay(views.Views, c.now()), lastFullDay(clones.Clones, c.now())
	for _, d := range views.Views {
		t.Views.add(d.Day.UTC().Format(dayFormat), d.Count)
	}
	for _, d := range clones.Clones {
		t.Clones.add(d.Day.UTC().Format(dayFormat), d.Count)
	}
	t.Views.roll(c.now())
	t.Clones.roll(c.now())

	if err := c.api.get(ctx, base+"/popular/referrers", auth, &referrers); err != nil {
		return err
	}
	t.Referrers = referrers
	if err := c.api.get(ctx, base+"/popular/paths", auth, &paths); err != nil {
		return err
	}
	root := "/" + p.GitHub
	for i, path := range paths {
		if len(path.Path) >= len(root) && strings.EqualFold(path.Path[:len(root)], root) {
			if inside := path.Path[len(root):]; inside == "" {
				paths[i].Path = "/"
			} else if inside[0] == '/' {
				paths[i].Path = inside
			}
		}
	}
	t.Paths = paths
	return nil
}
