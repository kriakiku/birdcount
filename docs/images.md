# Images

Social cards, banners and badges with live numbers. A template is a normal SVG file that you can draw in any editor.

```yaml
public_listen: ":9101"
projects:
  - name: icons
    github: acme/icons
    public:
      stars: stars
    images:
      repo: .birdcount
```

Every `*.svg` in that directory becomes two addresses. `.birdcount/og.svg` is served as `/icons/og.png` for social networks and as `/icons/og.svg` for READMEs. File names use `a-z`, `0-9`, `-` and `_`.

## Where templates live

- `images.repo`: a directory on the default branch of the repository set as `github`. It is read every hour, and only changed files are downloaded. A copy is kept next to the state file, so a restart works without GitHub.
- `images.dir`: a local directory, relative to the configuration file.

With both, a local file replaces the one with the same name from the repository.

## Numbers

| Placeholder | 1234567 becomes |
|---|---|
| `{{stars}}` | 1,234,567 |
| `{{stars:short}}` | 1.2M |
| `{{stars:plain}}` | 1234567 |

The names are the fields of [`public`](public-json.md), so a template can never show a number that you did not publish. Placeholders work in text and in attributes.

`data-if="stars"` removes an element while the number is zero or not known. Without it the picture waits until every number is known.

## Date and version

These need no setting, so an icon can be a calendar page or show the current version:

| Placeholder | Example |
|---|---|
| `{{today:day}}`, `{{today:weekday}}`, `{{today:month}}` | 26, Sat, Dec |
| `{{release}}`, `{{release:major}}` | v2.4.1, 2 |

`release` is the tag of the latest release on GitHub, read every hour. The day changes at midnight in the time zone of the `TZ` variable, UTC by default. Pictures are checked every five minutes.

## Layout

Inside one `<text>` everything flows by itself:

```xml
<text x="96" y="540"><tspan fill="#fff">{{stars}}</tspan> stars, {{icons_served}} icons served</text>
```

For icons and separate elements use a row. `data-row` is the gap between its children. The first child stays where you drew it, and the others follow:

```xml
<g data-row="28">
  <g data-row="10"><path d="..."/><text y="22">{{stars}} stars</text></g>
  <text y="22">/</text>
  <g data-row="10"><path d="..."/><text y="22">{{icons_served}} served</text></g>
</g>
```

| Attribute | Meaning |
|---|---|
| `data-row` | Gap between the children |
| `data-x` | Where the row is attached, instead of the place of its first child |
| `data-align` | `start`, `middle` or `end` of the row is at `data-x` |

Rows can be nested. Move a row with `translate` if you like, but do not scale or rotate it or anything around it. For a single text use `text-anchor`.

## Fonts

The image contains [Inter](https://github.com/rsms/inter) in all weights. Put other `.ttf` and `.otf` files next to the templates. Text becomes outlines in the served SVG, so it looks the same everywhere.

## Rules

- `width` and `height` are needed, up to 4096.
- Pictures inside a template have to be embedded as `data:` addresses.
- A broken template keeps the last good picture, writes the reason to the log and sets `birdcount_source_up{source="images"}` to 0. The first picture appears once its numbers are known.

Outside the container, birdcount needs the `resvg` and `usvg` programs of [resvg](https://github.com/linebender/resvg) 0.51 or newer in `PATH`.
