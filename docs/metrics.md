# Metrics

`/metrics` on `listen`, in the Prometheus text format. Scrape it once a minute.

## Usage

| Metric | Type | Labels |
|---|---|---|
| `birdcount_served_total` | counter | `project`, `from` = `cache`, `servers` |
| `birdcount_cloudflare_requests_total` | counter | `project`, `cache`, `status` |
| `birdcount_downloads_total` | counter | `project`, `from` = `github_releases`, `npm`, `crates`, `docker` |

## GitHub

| Metric | Type | Labels |
|---|---|---|
| `birdcount_github_stars`, `_forks`, `_watchers`, `_open_issues` | gauge | `project` |
| `birdcount_github_views_total`, `birdcount_github_clones_total` | counter | `project` |
| `birdcount_github_view_uniques_1d`, `birdcount_github_clone_uniques_1d` | gauge | `project` |
| `birdcount_github_view_uniques_14d`, `birdcount_github_clone_uniques_14d` | gauge | `project` |
| `birdcount_github_referrer_views_14d`, `birdcount_github_referrer_uniques_14d` | gauge | `project`, `referrer` |
| `birdcount_github_path_views_14d`, `birdcount_github_path_uniques_14d` | gauge | `project`, `path` |

Referrers and pages are the top 10 of the last 14 days. They overlap from day to day and must not be summed over time.

## Sponsors and links

| Metric | Type | Labels |
|---|---|---|
| `birdcount_sponsors` | gauge | `account`, `kind` = `recurring`, `one_time` |
| `birdcount_sponsors_monthly_income_usd`, `_next_payout_usd`, `_lifetime_usd` | gauge | `account` |
| `birdcount_sponsor_events_total` | counter | `account`, `event` |
| `birdcount_link_clicks_total` | counter | `project`, `link`, `client` = `browser`, `automated` |
| `birdcount_link_param_clicks_total` | counter | `project`, `link`, `param`, `value` |

## Health

| Metric | Type | Labels |
|---|---|---|
| `birdcount_source_up` | gauge | `source`, `name` |
| `birdcount_source_last_success_timestamp_seconds` | gauge | `source`, `name` |
| `birdcount_counted_until_timestamp_seconds` | gauge | `project`, `source` |
| `birdcount_missed_seconds_total` | counter | `project`, `source` |
| `birdcount_state_saved_timestamp_seconds` | gauge | |
| `birdcount_build_info` | gauge | `version` |

Ready alerts are in [examples/alerts.yml](../examples/alerts.yml).

## Queries

Everything served so far:

```promql
sum by (project) (birdcount_served_total)
```

Share of requests answered by the Cloudflare cache:

```promql
sum(increase(birdcount_cloudflare_requests_total{cache=~"hit|stale|updating"}[1d]))
  / sum(increase(birdcount_cloudflare_requests_total[1d]))
```

Requests that ended with 404:

```promql
sum by (cache) (increase(birdcount_cloudflare_requests_total{status="404"}[1d]))
```

Downloads per day by registry:

```promql
sum by (from) (increase(birdcount_downloads_total{project="icons"}[1d]))
```

Clicks by source:

```promql
sum by (value) (increase(birdcount_link_param_clicks_total{project="icons", link="sponsor", param="metadata_source"}[7d]))
```
