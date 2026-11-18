# Apsis identity: Reference

Reference is the selected Apsis identity. The production assets are in
`web/public/brand/` and the shared color and typography tokens are in
`web/src/reference.css`.

The symbol combines an open A, an orbital crossbar and a blue reference point.
The title-case Apsis wordmark uses IBM Plex Sans at weight 550 and −0.015 em
tracking. The supplied SVG lockups have outlined letters to preserve that
letter spacing without depending on font loading. Use primary artwork on
light surfaces and reversed artwork on dark surfaces. Keep at least one
reference-point diameter clear around the mark. Preserve SVG proportions.
The workspace header uses a compact lockup so Explore and Analysis remain tabs.

Headings use the locally bundled, original IBM Plex Sans variable font.
Interface body text retains the Workbench system sans, with monospace and
tabular numerals for measurements. The font license is shipped at
`/fonts/ibm-plex-sans/OFL.txt` and attributed on Sources. No remote font or
logo requests are required. Vite copies these public assets into the build
that Go embeds.

Core colors:

| Role | Light | Dark |
| --- | --- | --- |
| Canvas | #F4F7FA | #101E2C |
| Main text / wordmark | #19344C | #EDF3FA |
| Action accent / logo point | #245DC1 | #A9C8FF |
| Secondary text | #546679 | #B4C4D5 |
| Divider | #CBD5E1 | #4C6278 |

Supporting slate surface colors are defined alongside these tokens. Orbit
classes, operational LEDs, warning colors and the Earth texture retain their
existing meanings. Public pages share the identity tokens with the workspace.

## Production assets

Use the supplied [primary lockup](../../web/public/brand/lockup-primary.svg) on light backgrounds and [inverse lockup](../../web/public/brand/lockup-inverse.svg) on dark backgrounds. Standalone marks and the favicon are in [web/public/brand](../../web/public/brand/). The [font license](../../web/public/fonts/ibm-plex-sans/OFL.txt) accompanies the bundled typeface.

GitHub’s project README uses these same lockups with a theme-aware picture element. The Workbench interface remains utilitarian: 16 px body text, readable supporting labels, visible tabs, bordered controls and aligned measurements.
