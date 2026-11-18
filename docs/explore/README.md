# Explore and appearance

## Exploring the catalog

Search by name or NORAD ID, select an object from the list or globe, and inspect its orbital elements and enrichment. The existing layout is retained; additional information is disclosed within the inspector.

- **Filters:** one button reveals object type, element age, country/ownership, owner/operator, operational status, and launch-year controls. Removable chips show active filters. Globe visibility and the search list use the same filters; search further narrows the list. Type conflicts retain every confirmed classification, so an object can match several types. Missing classifications appear as Unknown. An inspected object remains selected when hidden by a filter, with an explanatory note.
- **Freshness:** the prominent element age is relative to simulation time. Hover, focus, or tap the `(i)` beside **Elset age** for age at current UTC, threshold definitions, and the simulation-time distinction, including during historical playback. Defaults are fresh through 72 hours, aging through 336 hours, and stale beyond that; future epochs are reported separately. Set `APSIS_FRESH_HOURS` and `APSIS_STALE_HOURS` during deployment to change these application heuristics. These labels are not accuracy guarantees. Filters always use the latest elements at current UTC.
- **Orbital history:** expand **Orbital history & sources**, then choose **Visualize at epoch**. The selected object's previous element set is propagated at its epoch and simulation pauses. Other objects retain their latest elements. The inspector identifies historical mode; enrichment remains current. **Return to latest elements** or selecting another object restores the previous simulation time and pause state. Element sets with multiple source observations are grouped together, and distinct same-epoch revisions remain selectable.
- **Enrichment age:** snapshot age and import age are distinct. The overview reports the oldest contributing snapshot; source details retain exact snapshot, import, and fetch times. Old source facts are not silently presented as current observations.
- **Propagation failures:** failed points are hidden and counted. The selected object's inspector explains the model's error, including decay or invalid elements. It does not silently substitute a different orbit.

Positions update once a second. Pause, Now, Snapshot epoch, and Reset view remain available. Historical positions are estimates from the selected elements, not measured tracks.

## Local Earth backdrop

The globe uses a bundled 4096×2048 [NASA Blue Marble: Next Generation](https://science.nasa.gov/earth/earth-observatory/blue-marble-next-generation/base-map/) JPEG (681 KiB). Credit: NASA Earth Observatory / Reto Stöckli (NASA GSFC), served by NASA GIBS. The original image and acquisition metadata, including its source URL and SHA-256, live in `web/public/earth/`. Vite copies them into the Go executable; builds and normal operation do not fetch imagery. This is a static composite, with an ellipsoid surface and a subtle atmospheric rim. Camera-facing lighting keeps the backdrop readable; it does not represent the current day/night boundary.

Camera altitude is limited to 5,000–100,000 km above the ellipsoid, including while tilted. Reset view returns to 23,000 km. These orbital viewing distances avoid exposing detail beyond the texture's resolution. Imagery loads independently of the catalog; if the image is unavailable, points still render over the plain globe. The image adds a small initial download and GPU texture memory, without changing browser-side orbital propagation.

## Orbit colors and visibility

All orbit classes are enabled on each page load. Open **Orbit classes** in the left pane to select/deselect any combination using checkboxes, or use **Select all / Deselect all**. The class selection intersects the existing filters, applies to the list and globe, and determines the catalog used by place-based pass searches. Counts beside each class are full-catalog totals, including objects that cannot currently propagate. An inspected object remains available in the inspector if its class is hidden. Selected points keep their class color and use a larger size with a white outline.

Colors use exclusive approximate categories derived locally from OMM mean elements, in precedence order:

| Class | Color | Display rule |
|---|---|---|
| Unknown | Gray | Invalid mean motion/eccentricity/inclination or below-surface mean perigee |
| HEO | Pink | Eccentricity ≥0.25; **highly elliptical**, rather than the alternative meaning “high Earth orbit” |
| GEO | Gold | Period within 15 minutes of 1,436.068 minutes and eccentricity <0.01; includes inclined near-circular geosynchronous orbits |
| LEO | Teal | Mean apogee ≤2,000 km |
| MEO | Blue | Mean perigee ≥2,000 km and mean apogee <35,786 km |
| Other | Yellow-green | Remaining crossing, transfer, and high orbits |

Mean altitudes use the same WGS-72 constants as the history charts. These are application display heuristics, not a replacement for source classifications or a claim of geostationary operation. The broad altitude regions follow [ESA's orbit overview](https://www.esa.int/ESA_Multimedia/Images/2024/12/Where_and_why_we_whizz_around_Earth); the eccentricity and near-synchronous tolerances are explicit application choices. Historical selection updates that object's class using the selected element set and restores its latest class on return. The globe legend and expandable classification guide explain the colors and rules without requiring upstream access.

Targeted checks: `node scripts/orbits-calculations.cjs` from `web/` after installing existing dependencies; `web/scripts/orbits-smoke.cjs` with Playwright against a seeded local instance checks actual point visibility/colors, all/none/multiple selections, inspector visibility notices, mobile layout, and same-origin-only browser requests.

## Appearance

Use the header's **sun / moon** button (sun switches to light mode; moon switches to dark mode) to switch themes. On first use, Apsis follows the browser's system color preference. An explicit choice is saved on that browser and synchronized across open tabs; if browser storage is unavailable, switching still works for the session. Light mode styles the application panels, forms, charts, tooltips, and metadata while retaining a dark orbital canvas for imagery and point contrast. The wording describes the catalog and source snapshots without implying that provider ingestion is offline or that every displayed position is a live observation. Historical source names and provenance remain unchanged.

## Workbench interface

The interface follows the Workbench style direction: blue actions, slate surfaces, compact, underlined workspace tabs, 16 px base text, supporting text at least 14 px, balanced spacing, and aligned numeric values. Light and dark palettes use the same hierarchy. Explore/Analysis tabs and desktop analysis groups remain visible. Supporting sections use labeled Show/Hide controls instead of small disclosure arrows. Existing system and saved theme preferences remain supported.


## Flag artwork

Country flag artwork: [flag-icons](https://github.com/lipis/flag-icons), MIT license by Panayiotis Lipiridis. SVGs and the license are bundled locally under `/flags/`; no flag CDN requests are made.
