# Apsis identity study

Three candidate identities for the existing Workbench product direction. These are review artifacts; they do not change the application.

Open `index.html` directly in a browser to compare the options. Each book has four pages: identity and positioning; logo and typography; color and application; voice and usage. The cover switches between light and dark treatments. Fonts, images and styles are bundled, so the books work offline without an application server or account.

| Direction | Wordmark | Character | Book |
| --- | --- | --- | --- |
| Reference | IBM Plex Sans, weight 550, −0.015 em tracking | Calm, analytical; closest continuation of Workbench | [HTML](01-reference.html) · [PDF](01-reference.pdf) |
| Meridian | Manrope, weight 650, −0.025 em tracking | Earth-centric, geographic, approachable | [HTML](02-meridian.html) · [PDF](02-meridian.pdf) |
| Vector | Barlow Semi Condensed Semibold, weight 600, +0.070 em tracking | Direct, compact, engineering instrument | [HTML](03-vector.html) · [PDF](03-vector.pdf) |

Direction names are labels for this review. The application name remains Apsis. Interface examples use illustrative data and retain the distinction between brand colors, orbital classifications and operational status colors.

## Assets

Each directory under `assets/logos/` contains ten standalone SVGs:

- `mark-primary.svg`, `mark-inverse.svg`, `mark-mono.svg`: symbols.
- `wordmark-primary.svg`, `wordmark-inverse.svg`, `wordmark-mono.svg`: outlined wordmarks.
- `lockup-primary.svg`, `lockup-inverse.svg`, `lockup-mono.svg`: horizontal symbol and wordmark combinations.
- `favicon.svg`: symbol on a rounded background.

The SVG wordmarks are paths, with no installed-font requirement. Preserve their proportions and supplied letter spacing. Primary, reversed and one-color versions are supplied separately. The favicon includes its own background; other assets have transparent backgrounds.

Meridian's copper reference point is #C77836 on light surfaces and #E9B57F on dark surfaces. It is decorative brand detail, not an operational state.

`previews/` contains the comparison overview and cover screenshots. `directions.json` records the positioning, color and typography choices.

## Fonts and licensing

The original, unmodified fonts are included under `assets/fonts/`, together with their SIL Open Font License files. `sources.json` records official source links, SHA-256 hashes and the weight and tracking used for each wordmark. Font licensing notices must accompany redistribution of the font files.

- [IBM Plex Sans](https://github.com/google/fonts/tree/main/ofl/ibmplexsans)
- [Manrope](https://github.com/google/fonts/tree/main/ofl/manrope)
- [Barlow Semi Condensed](https://github.com/google/fonts/tree/main/ofl/barlowsemicondensed)

`fonts.css` embeds these original fonts as data URLs for offline browser use. The typefaces have not been renamed or modified. SVG wordmarks contain document outlines, rather than redistributed modified fonts. Body typography in the application examples remains the Workbench system sans.

## Viewing and printing

Open the HTML files directly, or optionally serve this directory from the repository root:

```sh
python3 -m http.server 8091 --bind 127.0.0.1 --directory docs/brandbooks
```

Visit `http://127.0.0.1:8091`. The supplied PDFs are four A4 pages each. To recreate a PDF, use the book's Print / save PDF button with A4 paper, background graphics enabled and browser headers and footers disabled.

Checked in Chromium: desktop and 390 px mobile layouts, embedded font loading, SVG images, cover theme controls, no external network requests and no browser errors. Each PDF has four pages, with no overflowing page containers.
