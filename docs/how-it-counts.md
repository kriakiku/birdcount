# How it counts

## Windows

Cloudflare and your servers are counted in closed windows that end at least 5 minutes ago and last up to an hour. The position moves only after a window is counted. A failed request or a stopped service leaves it where it was, and the next run continues from there.

If Cloudflare no longer has the data, birdcount moves to the oldest moment it still offers and adds the gap to `birdcount_missed_seconds_total`. How long the data is kept depends on the plan. birdcount asks Cloudflare for the limit of your zone.

An `origin.query` without a result is asked again for 24 hours, then the window is skipped and reported as missed.

After downtime the missed traffic arrives at once, so a graph shows a step at that moment. The totals are right.

## Served from the cache

`from_cache` counts answers with status 2xx or 304 and the cache status `hit`, `stale` or `updating`. `revalidated` is left out, because such a request also reaches your servers and is counted there.

`birdcount_cloudflare_requests_total` has everything, if you prefer another definition.

## GitHub

Views and clones are kept by day. GitHub can correct a day later, so the highest answer wins, and days older than a month are folded into the total.

Release downloads are kept by file with the highest number seen. Checksums, signatures and SBOM files are left out.

## Registries

- **npm** reports by day since 2015. The last 30 days are read again on every run, because npm fills them in late. npm sometimes has gaps in its own history.
- **crates.io** and **Docker Hub** report a total. birdcount never lets it go down.
- **GitHub Container Registry** has no API for download counts.

## Schedule

| Source | Every |
|---|---|
| Links | minute |
| Cloudflare, your servers | 5 minutes |
| Images | 5 minutes |
| Repository | 15 minutes |
| Everything else | hour |

A failed source is tried again after 5 minutes.
