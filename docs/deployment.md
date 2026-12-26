# Deployment

[examples/docker-compose.yml](../examples/docker-compose.yml) is a good start.

## Reverse proxy

`listen` is private: it shows income and every number you did not publish. Expose only `public_listen`:

```nginx
location = /stats.json { proxy_pass http://127.0.0.1:9101/icons.json; }
location /go/          { proxy_pass http://127.0.0.1:9101; }
```

Do not cache `/go/`, or clicks are lost.

## Several servers

Every number must be counted in one place only.

- Run **one** birdcount with `projects` and `sponsors`. A second one reads the same totals, and adding them up doubles everything. After downtime it catches up by itself.
- Run one with only `links` on **each** server that receives visitors. Each counts its own clicks, so the sum is right, and a link keeps working when a server is down.

`origin.query` should add up all servers itself:

```yaml
origin:
  url: http://victoriametrics:8428
  query: sum(increase(icons_requests_total[$window]))
```

## Backups

Back up the state file. The history in it cannot be loaded again. It is replaced atomically, so it can be copied at any time.

A damaged file stops the start instead of counting from zero. If the file cannot be written, the metrics stop changing and `birdcount_state_saved_timestamp_seconds` stays behind.

## Moving an older counter

Tell birdcount what is already counted and from which moment to continue:

```yaml
cloudflare:
  zone: 0123456789abcdef0123456789abcdef
  since: 2026-12-26T00:09:00Z
  base: 473884
origin:
  url: http://victoriametrics:8428
  query: sum(increase(icons_requests_total[$window]))
  base: 99379
```

`since` is used only on the first run. `base` is added to the published total and to `birdcount_served_total`, and has to stay in the configuration.
