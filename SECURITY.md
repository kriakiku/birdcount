# Security

Report a vulnerability through [GitHub private reporting](https://github.com/kriakiku/birdcount/security/advisories/new), not in a public issue. The latest release gets fixes.

## What to expect

- `listen` has no authentication and shows income. Keep it on a private network. Only `public_listen` is made for the internet.
- Tokens are read from files or variables, are never written to the state, and a configuration file with a token in it is refused. Give them only the read rights in [Configuration](docs/configuration.md#tokens).
- Links lead only to the configured address. A click can change nothing but allowed query parameters.
- Image templates can use only public numbers and cannot load files or addresses. They are drawn by resvg in a separate process with a time limit. Whoever can push to the repository can still change what the pictures show.
- The image has no shell, runs as an unprivileged user and needs to write only to `/data`.
