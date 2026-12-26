# Configuration

A YAML or JSON file given with `--config`, environment variables, or both. Start from [examples/full.yaml](../examples/full.yaml).

`--check-config` validates everything and exits. `--version` prints the version. There are no other arguments.

## Environment variables

Any setting can be a variable: the prefix is `BIRDCOUNT_`, levels are separated by two underscores, and list items are numbers from 0.

```sh
BIRDCOUNT_GITHUB_TOKEN_FILE=/run/secrets/github
BIRDCOUNT_PROJECTS__0__NAME=icons
BIRDCOUNT_PROJECTS__0__CLOUDFLARE__PATHS__0=/color/
```

- Variables win over the file.
- A list of plain values, such as `paths`, is replaced as a whole.
- An unknown name or a skipped index stops the start.
- Names in capitals become lower case. Link parameters written with lower case letters keep their case: `BIRDCOUNT_PROJECTS__0__LINKS__0__PARAMS__customerId`.
- In Kubernetes set `enableServiceLinks: false` if a service is called `birdcount`, because Kubernetes adds its own `BIRDCOUNT_*` variables.

## Top level

| Setting | Meaning |
|---|---|
| `listen` | Address of `/metrics` and `/healthz`, `:9100` by default. Keep it private. |
| `public_listen` | Address of the public JSON and links. Off by default. |
| `state` | State file. By default `state.json` in the working directory, which is `/data` in the image. Its directory must be writable. |
| `github_token_file` | GitHub token. The value itself is accepted only as `BIRDCOUNT_GITHUB_TOKEN`. |
| `cloudflare_token_file` | Cloudflare token. The value itself is accepted only as `BIRDCOUNT_CLOUDFLARE_TOKEN`. |
| `projects`, `sponsors` | See below. At least one is needed. |

## `projects`

History belongs to `name`. Rename a project and it starts from zero.

| Setting | Meaning |
|---|---|
| `github` | `owner/repository`. With a token also views, clones, referrers and popular pages. |
| `github_token_file` | Own token for this project. |
| `npm`, `crates`, `docker` | Package names. Docker Hub needs `namespace/image`. |
| `cloudflare.zone` | Zone ID, 32 characters. |
| `cloudflare.token_file` | Own token for this zone. |
| `cloudflare.hosts` | Count only these host names. |
| `cloudflare.paths` | Count only paths that start with one of these. `_` matches any character. |
| `origin.url` | Prometheus or VictoriaMetrics address. |
| `origin.query` | Query that returns one number: the requests that reached your servers during `$window`. |
| `origin.token_file` | Bearer token for that address. |
| `cloudflare.since`, `origin.since` | Where the first run starts, for example `2026-12-01T00:00:00Z`. By default counting starts now. |
| `cloudflare.base`, `origin.base` | Number added to the total, to [carry over an older counter](deployment.md#moving-an-older-counter). |
| `public` | Fields of the [public JSON](public-json.md). |
| `links` | Counted redirects, see below. |
| `images.repo` | Directory with [image templates](images.md) in the repository set as `github`, for example `.birdcount`. A `project.yaml` there adds a [project card](projects.md). |
| `images.dir` | Local directory with image templates, relative to the configuration file. Wins over `images.repo`. |

## `sponsors`

A list of accounts, each with `name`, `github` (a user or an organization with a GitHub Sponsors profile) and an optional `token_file`. Only counts and sums are read, never names of sponsors.

## `projects.links`

| Setting | Meaning |
|---|---|
| `name` | The link is `/<project>/go/<name>`. |
| `url` | Where it leads. |
| `params` | Parameters added to every click. |
| `pass` | Parameters taken from the click, by name or by prefix with `*`. By default `utm_*` and `metadata_*`. |
| `count` | Parameters to count and their known values. |

Details in [Links](links.md).

## Tokens

| Token | Rights |
|---|---|
| Cloudflare | Zone, Analytics, Read, only for the zones you count |
| GitHub traffic | Fine-grained token with Administration: Read on the repository |
| GitHub Sponsors | Token of the account owner. Classic tokens with `user` and `admin:org` are known to work. |

Token files are read again on every use, so a token can be changed without a restart. A source without enough rights fails alone, the others continue.

The image runs as user 65532, which must be able to read the token files.
