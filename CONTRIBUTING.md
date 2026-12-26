# Contributing

Bug reports and new sources are welcome. For anything larger than a fix, open an issue first.

```sh
go test -race ./...
go vet ./...
gofmt -l .
```

- **Dependencies.** The standard library and the YAML parser. A new dependency needs a very good reason.
- **Sources** never depend on each other. A source changes the state only with complete answers and must be safe to repeat.
- **Totals** never go down and never count the same thing twice. Every source has a test for a second run and for a restart.
- **Tests** use a local HTTP server. They never call a real API.
- **Privacy.** Nothing about single visitors or sponsors is stored. Income never becomes a public value.
- **Labels** come from the configuration or from a short list, never from visitors.
