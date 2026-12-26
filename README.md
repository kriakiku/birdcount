# birdcount

A small service that counts how much your open source projects are used and keeps the history that the sources forget.

It reads Cloudflare, GitHub, npm, crates.io, Docker Hub, GitHub Sponsors and Prometheus or VictoriaMetrics, serves Prometheus metrics, and can publish chosen totals as a public JSON file.

- **Works on a free Cloudflare plan.** Requests are counted by path, cache status and response status.
- **Survives downtime.** Time is counted in closed windows. After a stop it continues from the last counted one, as far back as the source allows, and reports what is lost.
- **Totals stay.** GitHub shows 14 days of traffic, birdcount keeps the sum. Deleted releases stay counted.
- **Small.** One binary, one state file, no database. The only dependency is the YAML parser.

## Run

```sh
docker run -d --name birdcount \
  -p 127.0.0.1:9100:9100 -p 127.0.0.1:9101:9101 \
  -v birdcount:/data \
  -v ./config.yaml:/config.yaml:ro \
  -v ./secrets:/run/secrets:ro \
  ghcr.io/kriakiku/birdcount --config /config.yaml
```

Or build it with `go build` and run `./birdcount --config config.yaml`. `--check-config` validates the configuration and exits.

The container runs as user 65532, which must be able to read the token files.

## Configuration

A YAML or JSON file, environment variables, or both. See [config.example.yaml](config.example.yaml).

Any setting can be a variable: the prefix is `BIRDCOUNT_`, levels are separated by two underscores, and list items are numbers from 0.

```sh
BIRDCOUNT_GITHUB_TOKEN_FILE=/run/secrets/github
BIRDCOUNT_PROJECTS__0__NAME=icons
BIRDCOUNT_PROJECTS__0__GITHUB=acme/icons
BIRDCOUNT_PROJECTS__0__CLOUDFLARE__PATHS__0=/color/
BIRDCOUNT_SPONSORS__0__NAME=acme
BIRDCOUNT_SPONSORS__0__GITHUB=acme
```

Variables win over the file. A list of plain values, such as `paths`, is replaced as a whole. An unknown name or a skipped index stops the start. In Kubernetes set `enableServiceLinks: false` if a service is called `birdcount`, because Kubernetes adds its own `BIRDCOUNT_*` variables.

### Top level

| Setting | Meaning |
|---|---|
| `listen` | Address of `/metrics` and `/healthz`, `:9100` by default. Keep it private. |
| `public_listen` | Address of the public JSON. Off by default. |
| `state` | State file, `state.json` by default. Its directory must be writable. Back it up: the history cannot be loaded again. |
| `github_token_file` | GitHub token. The value itself is accepted only as `BIRDCOUNT_GITHUB_TOKEN`. |
| `cloudflare_token_file` | Cloudflare token. The value itself is accepted only as `BIRDCOUNT_CLOUDFLARE_TOKEN`. |

Token files are read again on every use, so a token can be changed without a restart.

### `projects`

History belongs to `name`. Rename a project and it starts from zero.

| Setting | Meaning |
|---|---|
| `github` | `owner/repository`: stars, forks, watchers, open issues, release downloads. With a token also views, clones and referrers. |
| `github_token_file` | Own token for this project. |
| `npm`, `crates`, `docker` | Package names. Docker Hub needs `namespace/image`. |
| `cloudflare.zone` | Zone ID. |
| `cloudflare.token_file` | Own token for this zone. |
| `cloudflare.hosts` | Count only these host names. |
| `cloudflare.paths` | Count only paths that start with one of these. `_` matches any character. |
| `origin.url` | Prometheus or VictoriaMetrics address. |
| `origin.query` | Query that returns one number: the requests that reached your servers during `$window`. |
| `origin.token_file` | Bearer token for that address. |
| `cloudflare.since`, `origin.since` | Where the first run starts, for example `2026-12-01T00:00:00Z`. By default counting starts now. |
| `cloudflare.base`, `origin.base` | Number added to the total, to carry over an older counter. |
| `public` | Fields of the public JSON, see below. |

### `sponsors`

A list of accounts, each with `name`, `github` (a user or an organization) and an optional `token_file`. Only counts and sums are read, never names of sponsors, and none of it can be published in the public JSON.

### Tokens

| Token | Rights |
|---|---|
| Cloudflare | Zone, Analytics, Read, only for the zones you count |
| GitHub traffic | Fine-grained token with Administration: Read on the repository |
| GitHub Sponsors | Token of the account owner. Classic tokens with `user` and `admin:org` are known to work. |

A source without enough rights fails alone, the others continue.

## Public JSON

Nothing is public until a project has `public`, which maps your field names to values:

```yaml
public:
  icons_served: served
  stars: stars
```

`http://localhost:9101/icons.json` then returns:

```json
{"generated_at":"2026-12-26T12:00:00Z","icons_served":1551,"stars":195,"version":1}
```

Values: `served`, `from_cache`, `from_servers`, `stars`, `forks`, `views`, `clones`, `release_downloads`, `npm_downloads`, `crates_downloads`, `docker_pulls`. A value that is not known yet is left out.

`from_cache` counts successful answers with the cache status `hit`, `stale` or `updating`. `revalidated` is not included, because such a request also reaches your servers. `from_servers` is what `origin.query` returns, `served` is the sum of both.

## Metrics

| Metric | Labels |
|---|---|
| `birdcount_served_total` | `project`, `from` = `cache`, `servers` |
| `birdcount_cloudflare_requests_total` | `project`, `cache`, `status` |
| `birdcount_downloads_total` | `project`, `from` = `github_releases`, `npm`, `crates`, `docker` |
| `birdcount_github_stars`, `_forks`, `_watchers`, `_open_issues` | `project` |
| `birdcount_github_views_total`, `birdcount_github_clones_total` | `project` |
| `birdcount_github_view_uniques_14d`, `birdcount_github_clone_uniques_14d` | `project` |
| `birdcount_github_referrer_views_14d`, `birdcount_github_referrer_uniques_14d` | `project`, `referrer` |
| `birdcount_sponsors` | `account`, `kind` = `recurring`, `one_time` |
| `birdcount_sponsors_monthly_income_usd`, `_next_payout_usd`, `_lifetime_usd` | `account` |
| `birdcount_sponsor_events_total` | `account`, `event` |
| `birdcount_source_up`, `birdcount_source_last_success_timestamp_seconds` | `source`, `name` |
| `birdcount_counted_until_timestamp_seconds`, `birdcount_missed_seconds_total` | `project`, `source` |
| `birdcount_state_saved_timestamp_seconds` | |

Good to know:

- Cloudflare and origin are read every 5 minutes, the repository every 15 minutes, everything else every hour.
- After downtime the missed traffic arrives at once, so a graph shows a step at that moment.
- Referrers are the top 10 of the last 14 days. They overlap from day to day and must not be summed over time.
- Release downloads leave out checksums, signatures and SBOM files.
- npm sometimes has gaps in its own history.
- GitHub Container Registry has no API for download counts.

## License

[MIT](LICENSE)
