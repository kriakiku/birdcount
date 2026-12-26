# Links

Counted redirects, for example to your sponsors page.

```yaml
public_listen: ":9101"
projects:
  - name: icons
    links:
      - name: website
        url: https://icons.example.com
      - name: sponsor
        url: https://github.com/sponsors/acme
        params:
          metadata_campaign: icons
        count:
          metadata_source: [readme, site, docs]
```

This gives `/icons/go/website` and `/icons/go/sponsor`.

Use a different parameter in each place:

```markdown
[Sponsor](https://stats.example.com/icons/go/sponsor?metadata_source=readme)
```

## How parameters are mixed

1. The query of `url`
2. `params`, which win over it
3. Parameters of the click that `pass` allows, which win over both

`pass` is `utm_*` and `metadata_*` by default. An empty list allows none. The address itself can never be changed by a click.

## What is counted

- Every click, as `client="browser"` or `client="automated"`. Bots and link previews are recognised only if they introduce themselves.
- For browsers, each parameter in `count`. Values that are not listed become `other`, a missing parameter becomes `none`. Strangers cannot fill your database with made-up values.
- Repeated clicks of one person are counted each time, because nothing about visitors is stored: no addresses, cookies or referrers.

Clicks reach the metrics and the state file once a minute, or later while a slow source is being read. A normal stop saves them. A crash can lose the last ones.

## GitHub Sponsors

GitHub keeps `metadata_*` parameters with a sponsorship and shows them in the [transaction export](https://docs.github.com/en/sponsors/receiving-sponsorships-through-github-sponsors/viewing-your-sponsors-and-sponsorships#about-transaction-metadata). So the click counter shows interest, and the export shows what came of it.

GitHub answers 404 when such a value has anything but letters, digits, `-` and `_`. birdcount drops those values, so the visitor still arrives.
