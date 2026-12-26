package main

import (
	"context"
	"fmt"
	"time"
)

var npmStart = time.Date(2015, 1, 10, 0, 0, 0, 0, time.UTC)

func (c *collector) runNPM(ctx context.Context, p projectConfig) error {
	ps := c.st.project(p.Name)
	today := c.now().UTC().Truncate(24 * time.Hour)
	from := npmStart
	if ps.NPM != nil {
		from, _ = time.Parse(dayFormat, ps.NPM.From)
	}
	found := map[string]int64{}
	for from.Before(today) {
		to := from.AddDate(0, 0, 364)
		if to.After(today) {
			to = today
		}
		var out struct {
			Downloads []struct {
				Day   string `json:"day"`
				Count int64  `json:"downloads"`
			} `json:"downloads"`
		}
		address := fmt.Sprintf("%s/downloads/range/%s:%s/%s", c.api.npm, from.Format(dayFormat), to.Format(dayFormat), p.NPM)
		if err := c.api.get(ctx, address, secret{}, &out); err != nil {
			return err
		}
		for _, d := range out.Downloads {
			if d.Count > 0 {
				found[d.Day] = d.Count
			}
		}
		from = to.AddDate(0, 0, 1)
	}
	if ps.NPM == nil {
		ps.NPM = &ledger{}
	}
	for day, count := range found {
		ps.NPM.add(day, count)
	}
	ps.NPM.roll(c.now())
	return nil
}

func (c *collector) runCrates(ctx context.Context, p projectConfig) error {
	var out struct {
		Crate struct {
			Downloads int64 `json:"downloads"`
		} `json:"crate"`
	}
	if err := c.api.get(ctx, c.api.crates+"/api/v1/crates/"+p.Crates, secret{}, &out); err != nil {
		return err
	}
	ps := c.st.project(p.Name)
	ps.Crates = highest(ps.Crates, out.Crate.Downloads)
	return nil
}

func (c *collector) runDocker(ctx context.Context, p projectConfig) error {
	var out struct {
		Pulls int64 `json:"pull_count"`
	}
	if err := c.api.get(ctx, c.api.docker+"/v2/repositories/"+p.Docker+"/", secret{}, &out); err != nil {
		return err
	}
	ps := c.st.project(p.Name)
	ps.Docker = highest(ps.Docker, out.Pulls)
	return nil
}

func highest(known *int64, value int64) *int64 {
	if known != nil && *known > value {
		return known
	}
	return &value
}
