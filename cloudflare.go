package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	cloudflareRows   = 1000
	cloudflareMargin = 10 * time.Minute
)

func (c *collector) runCloudflare(ctx context.Context, p projectConfig) error {
	cf, auth := p.Cloudflare, c.cfg.cloudflare(p.Cloudflare.TokenFile)
	retention, err := c.cloudflareRetention(ctx, cf.Zone, auth)
	if err != nil {
		return err
	}
	ps, now := c.st.project(p.Name), c.now()
	if ps.Cloudflare == nil {
		ps.Cloudflare = &cloudflareState{Until: startAt(cf.Since, now), Requests: map[string]int64{}}
	}
	st := ps.Cloudflare
	if oldest := now.UTC().Add(cloudflareMargin - retention).Truncate(windowStep); st.Until.Before(oldest) {
		st.Missed += int64(oldest.Sub(st.Until).Seconds())
		st.Until = oldest
	}
	for _, w := range windows(st.Until, lastClosed(now)) {
		counts, err := c.cloudflareWindow(ctx, cf, auth, w)
		if err != nil {
			return err
		}
		for key, count := range counts {
			st.Requests[key] += count
		}
		st.Until = w.to
	}
	return nil
}

func (c *collector) cloudflareRetention(ctx context.Context, zone string, auth secret) (time.Duration, error) {
	if known, ok := c.retention[zone]; ok {
		return known, nil
	}
	query := fmt.Sprintf(`{viewer{zones(filter:{zoneTag:%q}){settings{httpRequestsAdaptiveGroups{enabled notOlderThan}}}}}`, zone)
	var out struct {
		Viewer struct {
			Zones []struct {
				Settings struct {
					Groups struct {
						Enabled      bool  `json:"enabled"`
						NotOlderThan int64 `json:"notOlderThan"`
					} `json:"httpRequestsAdaptiveGroups"`
				} `json:"settings"`
			} `json:"zones"`
		} `json:"viewer"`
	}
	if err := c.api.graphql(ctx, c.api.cloudflare, auth, query, nil, &out); err != nil {
		return 0, err
	}
	if len(out.Viewer.Zones) != 1 {
		return 0, errors.New("the token does not see this zone")
	}
	groups := out.Viewer.Zones[0].Settings.Groups
	if !groups.Enabled || groups.NotOlderThan <= 0 {
		return 0, errors.New("request analytics are not available for this zone")
	}
	c.retention[zone] = time.Duration(groups.NotOlderThan) * time.Second
	return c.retention[zone], nil
}

func (c *collector) cloudflareWindow(ctx context.Context, cf *cloudflareConfig, auth secret, w window) (map[string]int64, error) {
	var out struct {
		Viewer struct {
			Zones []struct {
				Groups []struct {
					Count      int64 `json:"count"`
					Dimensions struct {
						Cache  string `json:"cacheStatus"`
						Status int    `json:"edgeResponseStatus"`
					} `json:"dimensions"`
				} `json:"httpRequestsAdaptiveGroups"`
			} `json:"zones"`
		} `json:"viewer"`
	}
	if err := c.api.graphql(ctx, c.api.cloudflare, auth, cloudflareQuery(cf, w), nil, &out); err != nil {
		return nil, err
	}
	if len(out.Viewer.Zones) != 1 {
		return nil, errors.New("the token does not see this zone")
	}
	rows := out.Viewer.Zones[0].Groups
	if len(rows) >= cloudflareRows {
		return nil, errors.New("too many result rows")
	}
	counts := map[string]int64{}
	for _, row := range rows {
		counts[row.Dimensions.Cache+"/"+strconv.Itoa(row.Dimensions.Status)] += row.Count
	}
	return counts, nil
}

func cloudflareQuery(cf *cloudflareConfig, w window) string {
	filter := []string{
		fmt.Sprintf("datetime_geq:%q", w.from.Format(time.RFC3339)),
		fmt.Sprintf("datetime_lt:%q", w.to.Format(time.RFC3339)),
		`requestSource:"eyeball"`,
	}
	if len(cf.Hosts) > 0 {
		hosts := make([]string, len(cf.Hosts))
		for i, h := range cf.Hosts {
			hosts[i] = strconv.Quote(h)
		}
		filter = append(filter, "clientRequestHTTPHost_in:["+strings.Join(hosts, ",")+"]")
	}
	if len(cf.Paths) > 0 {
		paths := make([]string, len(cf.Paths))
		for i, p := range cf.Paths {
			paths[i] = fmt.Sprintf("{clientRequestPath_like:%q}", p+"%")
		}
		filter = append(filter, "OR:["+strings.Join(paths, ",")+"]")
	}
	return fmt.Sprintf(`{viewer{zones(filter:{zoneTag:%q}){httpRequestsAdaptiveGroups(limit:%d,filter:{%s}){count dimensions{cacheStatus edgeResponseStatus}}}}}`,
		cf.Zone, cloudflareRows, strings.Join(filter, ","))
}

func (s *cloudflareState) fromCache() int64 {
	var sum int64
	for key, count := range s.Requests {
		cache, status, _ := strings.Cut(key, "/")
		served := status == "304" || len(status) == 3 && status[0] == '2'
		if served && (cache == "hit" || cache == "stale" || cache == "updating") {
			sum += count
		}
	}
	return sum
}
