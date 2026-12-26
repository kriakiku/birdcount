package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const originWait = 24 * time.Hour

var errNoData = errors.New("the query returned no data yet")

func (c *collector) runOrigin(ctx context.Context, p projectConfig) error {
	ps, now := c.st.project(p.Name), c.now()
	if ps.Origin == nil {
		ps.Origin = &originState{Until: startAt(p.Origin.Since, now)}
	}
	st := ps.Origin
	for _, w := range windows(st.Until, lastClosed(now)) {
		count, err := c.originWindow(ctx, p.Origin, w)
		if errors.Is(err, errNoData) && now.Sub(w.to) > originWait {
			st.Missed += int64(w.to.Sub(w.from).Seconds())
		} else if err != nil {
			return err
		}
		st.Requests += count
		st.Until = w.to
	}
	return nil
}

func (c *collector) originWindow(ctx context.Context, o *originConfig, w window) (int64, error) {
	span := fmt.Sprintf("%ds", int64(w.to.Sub(w.from).Seconds()))
	params := url.Values{
		"query": {strings.ReplaceAll(o.Query, "$window", span)},
		"time":  {strconv.FormatInt(w.to.Unix(), 10)},
	}
	var out struct {
		Partial bool `json:"isPartial"`
		Data    struct {
			Type   string          `json:"resultType"`
			Result json.RawMessage `json:"result"`
		} `json:"data"`
	}
	address := strings.TrimRight(o.URL, "/") + "/api/v1/query?" + params.Encode()
	if err := c.api.get(ctx, address, secret{file: o.TokenFile}, &out); err != nil {
		return 0, err
	}
	if out.Partial {
		return 0, errors.New("the answer is partial")
	}
	if out.Data.Type != "vector" {
		return 0, fmt.Errorf("the query returned a %s, not a vector", out.Data.Type)
	}
	var series []struct {
		Value [2]any `json:"value"`
	}
	if err := json.Unmarshal(out.Data.Result, &series); err != nil {
		return 0, err
	}
	if len(series) == 0 {
		return 0, errNoData
	}
	if len(series) > 1 {
		return 0, fmt.Errorf("the query returned %d series, wrap it in sum()", len(series))
	}
	text, _ := series[0].Value[1].(string)
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(value) || value < 0 || value > 1e15 {
		return 0, fmt.Errorf("the query returned %q", text)
	}
	return int64(math.Round(value)), nil
}
