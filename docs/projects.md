# Project cards

A block "my other projects" for your websites. Every repository describes itself in `.birdcount/project.yaml`, and birdcount serves all of them as one file, `/projects.json` on `public_listen`.

```yaml
public_listen: ":9101"
projects:
  - name: icons
    github: acme/icons
    public:
      stars: stars
    images:
      repo: .birdcount
  - name: fonts
    github: acme/fonts
    images:
      repo: .birdcount
```

## The file

```yaml
title: Icons
description: Every icon in one place, as clean SVG
url: https://icons.example/
accent:
  light: "#c93d1c"
  dark: "#ff6b4a"
glow: ["#fb7185", "#22d3ee"]
```

| Field | Meaning |
|---|---|
| `title` | Name, up to 60 characters |
| `description` | One sentence, up to 200 characters |
| `url` | Where the card leads. Without it, the repository. |
| `accent.light`, `accent.dark` | Colour of the project on a light and on a dark background. Choose colours that are readable as text, with a contrast of at least 4.5:1. |
| `glow` | Up to three more colours for gradients. Can be left out. |

The icon is `icon.svg` in the same directory. Add `icon-dark.svg` if the first one is hard to see on a dark background. Both are [pictures](images.md) like any other: square, with `width` and `height`, and with [today's date or the latest version](images.md#date-and-version) if you like.

## The answer

```json
{"version":1,"projects":[{"name":"icons","title":"Icons","description":"Every icon in one place, as clean SVG","url":"https://icons.example/","repository":"https://github.com/acme/icons","icon":{"light":"icons/icon.svg","dark":"icons/icon-dark.svg"},"accent":{"light":"#c93d1c","dark":"#ff6b4a"},"glow":["#fb7185","#22d3ee"],"numbers":{"stars":195}}]}
```

- Projects come in the order of the configuration.
- Icon addresses are relative to `projects.json`. Replace `.svg` with `.png` for a bitmap. `icon` is missing if the project has none.
- `numbers` are the fields of [`public`](public-json.md), empty if nothing is published.
- A site can leave itself out by `name`.
- The file can be read from any site and cached for five minutes.

```js
const base = "https://stats.example/projects.json";
const { projects } = await (await fetch(base)).json();
const others = projects.filter((p) => p.name !== "icons");
const icon = (p) => p.icon && new URL(p.icon.light, base).href;
```

A mistake in `project.yaml` keeps the last good card, is written to the log and sets `birdcount_source_up{source="images"}` to 0. Without the file the project is not in the list.
