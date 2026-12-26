package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

var sponsorEvents = []string{"NEW_SPONSORSHIP", "CANCELLED_SPONSORSHIP", "TIER_CHANGE", "REFUND"}

func (c *collector) sponsorable(ctx context.Context, s sponsorConfig, fields string, after *string, into any) error {
	query := `query($login:String!,$after:String){repositoryOwner(login:$login){... on Sponsorable{hasSponsorsListing ` + fields + `}}}`
	if after == nil {
		query = strings.ReplaceAll(strings.ReplaceAll(query, ",$after:String", ""), ",after:$after", "")
	}
	variables := map[string]any{"login": s.GitHub}
	if after != nil {
		variables["after"] = *after
	}
	var out struct {
		Owner json.RawMessage `json:"repositoryOwner"`
	}
	if err := c.api.graphql(ctx, c.api.github+"/graphql", c.cfg.github(s.TokenFile), query, variables, &out); err != nil {
		return err
	}
	if len(out.Owner) == 0 || string(out.Owner) == "null" {
		return fmt.Errorf("%s is not found", s.GitHub)
	}
	var listing struct {
		Active bool `json:"hasSponsorsListing"`
	}
	if err := json.Unmarshal(out.Owner, &listing); err != nil {
		return err
	}
	if !listing.Active {
		return fmt.Errorf("%s has no GitHub Sponsors profile", s.GitHub)
	}
	return json.Unmarshal(out.Owner, into)
}

type pageInfo struct {
	More bool   `json:"hasNextPage"`
	End  string `json:"endCursor"`
}

func (c *collector) runSponsors(ctx context.Context, s sponsorConfig) error {
	var recurring, oneTime int64
	var after *string
	for {
		var out struct {
			List struct {
				Nodes []struct {
					OneTime bool `json:"isOneTimePayment"`
				} `json:"nodes"`
				Page pageInfo `json:"pageInfo"`
			} `json:"sponsorshipsAsMaintainer"`
		}
		err := c.sponsorable(ctx, s, `sponsorshipsAsMaintainer(first:100,after:$after,activeOnly:true,includePrivate:true){nodes{isOneTimePayment} pageInfo{hasNextPage endCursor}}`, after, &out)
		if err != nil {
			return err
		}
		for _, n := range out.List.Nodes {
			if n.OneTime {
				oneTime++
			} else {
				recurring++
			}
		}
		if !out.List.Page.More {
			break
		}
		after = &out.List.Page.End
	}
	st := c.st.sponsor(s.Name)
	st.Recurring, st.OneTime = &recurring, &oneTime
	return nil
}

func (c *collector) runIncome(ctx context.Context, s sponsorConfig) error {
	var money struct {
		Monthly int64 `json:"monthlyEstimatedSponsorsIncomeInCents"`
		Payout  int64 `json:"estimatedNextSponsorsPayoutInCents"`
	}
	if err := c.sponsorable(ctx, s, `monthlyEstimatedSponsorsIncomeInCents estimatedNextSponsorsPayoutInCents`, nil, &money); err != nil {
		return err
	}
	var lifetime int64
	var after *string
	for {
		var out struct {
			List struct {
				Nodes []struct {
					Cents int64 `json:"amountInCents"`
				} `json:"nodes"`
				Page pageInfo `json:"pageInfo"`
			} `json:"lifetimeReceivedSponsorshipValues"`
		}
		err := c.sponsorable(ctx, s, `lifetimeReceivedSponsorshipValues(first:100,after:$after){nodes{amountInCents} pageInfo{hasNextPage endCursor}}`, after, &out)
		if err != nil {
			return err
		}
		for _, n := range out.List.Nodes {
			lifetime += n.Cents
		}
		if !out.List.Page.More {
			break
		}
		after = &out.List.Page.End
	}
	st := c.st.sponsor(s.Name)
	st.MonthlyCents, st.PayoutCents, st.LifetimeCents = &money.Monthly, &money.Payout, &lifetime
	return nil
}

func (c *collector) runEvents(ctx context.Context, s sponsorConfig) error {
	var fields strings.Builder
	for _, event := range sponsorEvents {
		fmt.Fprintf(&fields, "%s:sponsorsActivities(first:1,period:ALL,actions:[%s],includePrivate:true){totalCount} ", event, event)
	}
	var raw map[string]json.RawMessage
	if err := c.sponsorable(ctx, s, fields.String(), nil, &raw); err != nil {
		return err
	}
	totals := map[string]int64{}
	for _, event := range sponsorEvents {
		var activity struct {
			Total int64 `json:"totalCount"`
		}
		if err := json.Unmarshal(raw[event], &activity); err != nil {
			return fmt.Errorf("%s: %w", event, err)
		}
		totals[event] = activity.Total
	}
	st := c.st.sponsor(s.Name)
	if st.Events == nil {
		st.Events = map[string]int64{}
	}
	for _, event := range sponsorEvents {
		key := strings.ToLower(event)
		st.Events[key] = max(st.Events[key], totals[event])
	}
	return nil
}
