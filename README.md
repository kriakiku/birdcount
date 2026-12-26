<div align="center">

![birdcount](docs/brand/banner.svg)

**Requests, downloads, stars, visitors, sponsors and clicks of your projects, in one small service that keeps the history.**

[![CI](https://github.com/kriakiku/birdcount/actions/workflows/ci.yml/badge.svg)](https://github.com/kriakiku/birdcount/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/kriakiku/birdcount?color=ff7a59)](https://github.com/kriakiku/birdcount/releases)
[![Image](https://img.shields.io/badge/ghcr.io-kriakiku%2Fbirdcount-2496ED?logo=docker&logoColor=white)](https://github.com/kriakiku/birdcount/pkgs/container/birdcount)
[![License: MIT](https://img.shields.io/badge/license-MIT-ffc857)](LICENSE)

[Quick start](#quick-start) · [Configuration](docs/configuration.md) · [Metrics](docs/metrics.md) · [Public JSON](docs/public-json.md) · [Links](docs/links.md) · [Deployment](docs/deployment.md)

</div>

GitHub forgets your visitors after 14 days. Cloudflare keeps your requests for a month or less. npm, crates.io and Docker Hub each show their own number on their own page. birdcount asks them all, adds the answers up and never forgets a total.

```mermaid
flowchart LR
  CF[Cloudflare] --> B
  GH[GitHub] --> B
  R[npm, crates.io, Docker Hub] --> B
  S[GitHub Sponsors] --> B
  P[Your servers through Prometheus] --> B
  V[Visitors] -- "/go/sponsor" --> B
  B((birdcount)) -- "/metrics" --> G[Prometheus, Grafana]
  B -- "/icons.json" --> W[Your website]
```

## What it counts

| Source | Numbers |
|---|---|
| **Cloudflare** | Requests by path, cache status and response status. Works on the free plan. |
| **Your servers** | Requests that got past the cache, from any Prometheus or VictoriaMetrics query |
| **GitHub** | Stars, forks, watchers, open issues, views, clones, unique visitors, referrers, popular pages, release downloads |
| **Registries** | npm, crates.io and Docker Hub downloads |
| **GitHub Sponsors** | Active sponsors, monthly income, next payout, lifetime total, new and cancelled sponsorships |
| **Links** | Clicks on your own redirects, by campaign and source |

## Why this one

- **It survives downtime.** Traffic is counted in closed windows. After a stop birdcount continues from the last counted window and reports any time it could not recover.
- **It keeps totals.** Views older than 14 days and downloads of deleted releases stay counted.
- **It is private by default.** Nothing is public until you list it. Income cannot be published at all. Clicks are counted without storing addresses, cookies or referrers.
- **It is small.** One binary, one JSON state file, no database, one dependency: the YAML parser.

## Quick start

```yaml
# config.yaml
projects:
  - name: icons
    github: acme/icons
    npm: "@acme/icons"
```

```sh
docker run -d --name birdcount -p 127.0.0.1:9100:9100 \
  -v birdcount:/data -v ./config.yaml:/config.yaml:ro \
  ghcr.io/kriakiku/birdcount:0.1 --config /config.yaml

curl http://127.0.0.1:9100/metrics
```

```text
birdcount_github_stars{project="icons"} 195
birdcount_downloads_total{project="icons",from="github_releases"} 44
birdcount_downloads_total{project="icons",from="npm"} 574
```

No token is needed for this. [Add tokens](docs/configuration.md#tokens) for Cloudflare, GitHub traffic and Sponsors.

With Go instead of Docker: `go install github.com/kriakiku/birdcount@latest`.

## Show the numbers on your site

```yaml
public_listen: ":9101"
projects:
  - name: icons
    github: acme/icons
    npm: "@acme/icons"
    public:
      stars: stars
      downloads: npm_downloads
```

```js
const { stars, downloads } = await (await fetch("https://stats.example.com/icons.json")).json();
```

Every project has its own address and its own fields. [More about the public JSON](docs/public-json.md).

## Count clicks

```yaml
links:
  - name: sponsor
    url: https://github.com/sponsors/acme
    params:
      metadata_campaign: icons
    count:
      metadata_source: [readme, site, docs]
```

`/go/sponsor?metadata_source=readme` leads to `github.com/sponsors/acme?metadata_campaign=icons&metadata_source=readme` and counts the click. [More about links](docs/links.md).

## Examples

| File | What it shows |
|---|---|
| [minimal.yaml](examples/minimal.yaml) | One project, no tokens |
| [full.yaml](examples/full.yaml) | Every source |
| [links.yaml](examples/links.yaml) | Only links, for a server that receives visitors |
| [birdcount.env](examples/birdcount.env) | The same settings as environment variables |
| [docker-compose.yml](examples/docker-compose.yml) | A locked down container |
| [prometheus.yml](examples/prometheus.yml), [alerts.yml](examples/alerts.yml) | Scraping and alerts |

## Documentation

- [Configuration](docs/configuration.md): every setting, environment variables, tokens
- [Metrics](docs/metrics.md): every metric, queries for Grafana
- [Public JSON](docs/public-json.md): publishing totals
- [Links](docs/links.md): counted redirects and tracking parameters
- [Deployment](docs/deployment.md): reverse proxy, several servers, backups, moving an older counter
- [How it counts](docs/how-it-counts.md): windows, gaps and the limits of each source
- [Contributing](CONTRIBUTING.md), [Security](SECURITY.md), [Changelog](CHANGELOG.md)

## License

[MIT](LICENSE). The banner uses outlines of [Bricolage Grotesque](https://github.com/ateliertriay/bricolage), SIL Open Font License.
