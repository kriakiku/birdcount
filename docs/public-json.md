# Public JSON

Each project can have its own public file at `/<name>/stats.json` on `public_listen`. A project without `public` has none.

```yaml
public_listen: ":9101"
projects:
  - name: icons
    github: acme/icons
    cloudflare:
      zone: 0123456789abcdef0123456789abcdef
    public:
      icons_served: served
      stars: stars
```

The names on the left are yours, the values on the right come from this table:

| Value | Meaning |
|---|---|
| `served` | `from_cache` and `from_servers` together |
| `from_cache` | Successful answers from the Cloudflare cache |
| `from_servers` | Result of `origin.query` |
| `stars`, `forks` | From the repository |
| `views`, `clones` | Repository traffic since birdcount started, plus the 14 days before |
| `release_downloads`, `npm_downloads`, `crates_downloads`, `docker_pulls` | Downloads |

```json
{"generated_at":"2026-12-26T12:00:00Z","icons_served":1551,"stars":195,"version":1}
```

- A value that is not known yet is left out, so give your site a fallback.
- `version` changes only if the format does.
- The file can be read from any site (`Access-Control-Allow-Origin: *`) and cached for a minute.
- Whoever knows the name of a project can read its file. Publish only what everybody may see. Sponsors and income are not available here.
