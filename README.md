# Apsis

An orbital-object explorer with one Go application, embedded Vite/TypeScript browser assets, and PostgreSQL. CesiumJS renders the globe; Satellite.js propagates orbital elements in a Web Worker. Docker Compose runs one application container and one database container. There is no NATS or separate frontend service.

The selected [Reference identity](docs/branding.md) supplies the SVG logo, local IBM Plex Sans headings, and shared light/dark colors across the Workbench workspace and information pages.

Signed-in analysts use the [Investigations tab](docs/saved-investigations.md) to browse private saved work, review captured runs, and edit notes with revision protection. Analysis provides an Add to investigation action for saving ad-hoc results without leaving the calculation. Portable JSON import/export remains available.

## Tests and CI

[Testing and GitHub CI](docs/testing.md) describes the hosted push/PR workflow, disposable PostgreSQL fixtures, race-enabled Go checks, browser calculation tests, Playwright reports, and Docker packaging verification. The aggregate **CI ready** check is intended for future branch protection; no protection or deployment is enabled by the workflow.

## Local development

```sh
mkdir -p data/raw
chmod 2775 data/raw
export APSIS_DATA_GID="$(id -g)"
docker compose up --build -d
docker compose exec app apsis import --file /data/celestrak-active.ndjson --source celestrak-active-local
```

Open http://localhost:8080. The ignored `data/` directory is mounted read-only for input; its `raw/` subdirectory is also mounted at writable `/snapshots` for exact response archives. The app joins `APSIS_DATA_GID` (default 1000) so it can write the archive without running as root. Default startup and browser use never contact data providers. To obtain data explicitly:

```sh
docker compose exec app apsis pull --provider all
docker compose exec app apsis pull-status
```

Built-in providers are `supgp-iss`, `supgp-gps`, `supgp-starlink`, `supgp-planet`, `supgp-glonass`, `supgp-css`, `supgp-intelsat`, `supgp-telesat`, `launches-upcoming`, `launches-recent`, `omm-active`, `omm-debris`, `omm-rocket-bodies`, `omm-geo-zone`, `omm-analyst`, `satcat`, `gcat`, `gcat-extended`, `satcat-owners`, `satcat-sites`, `gcat-orgs`, `socrates`, `noaa-kp`, and `noaa-f107`. `all` runs them sequentially. Recent requests are deferred by provider safety intervals; failed providers pause until investigated. The browser serves assets, Earth imagery, and runtime workers locally. Its content security policy permits only same-origin connections.

Orbital coverage combines CelesTrak's active group, debris-name (`NAME=DEB`), rocket-body-name (`NAME=R%2FB`), GEO protected zone plus (`SPECIAL=GPZ-PLUS`), and analyst group queries. These documented selections broaden debris, rocket-body, and inactive GEO coverage; they are not a complete catalog or a guarantee of object classification. Inactive LEO payloads remain incompletely covered. Object types and operational status still come from confirmed SATCAT/GCAT enrichment. Unnamed analyst objects display their NORAD identifier. Overlapping elements deduplicate while each source observation and all orbital history remain retained. See [CelesTrak GP query documentation](https://celestrak.org/NORAD/documentation/gp-data-formats.php).

CelesTrak pulls share a database lock across feeds and replicas. An HTTP or validation failure pauses the CelesTrak family until the failed provider is investigated and explicitly resumed. Missing-archive backfills cannot bypass CelesTrak request floors. Development without the scheduled override remains offline; local files can seed the same importer.


```sh
docker compose logs -f app
docker compose down
```

Database data persists in the `postgres` volume. Only the application is exposed, on all IPv4 interfaces at port 8080. Other LAN machines can use `http://<host-LAN-IP>:8080`; firewall rules are managed separately. Public browsing remains available; shared enrichment reviews and account management require a signed-in administrator. [Create your first administrator and configure accounts](docs/accounts.md). There are no default credentials or open registration. Application roles do not grant restricted-source access; Space-Track integration and PostgreSQL row-level security remain deferred. Configure HTTPS before sharing authenticated access.

With native Go 1.24+ and Node 22+:

```sh
docker compose -f compose.yaml -f compose.dev.yaml up -d db
cd web
npm ci
npm run build
cd ..
APSIS_AUTH_COOKIE_SECURE=false DATABASE_URL='postgres://apsis:apsis@localhost:5432/apsis?sslmode=disable' go run ./cmd/apsis serve
```

The development override exposes PostgreSQL on loopback port 5432. Build the browser before compiling Go: `internal/server/dist` is embedded into the executable. `npm run dev` starts Vite with `/api` proxied to port 8080. Runtime assets are copied locally by Vite. Production container builds compile and embed them automatically.

## Raw snapshots and offline seeding

Managed raw payloads now follow a deployment-configured [retention policy](docs/retention.md): 30 days for accepted captures, 14 days for rejected captures, and daily cleanup. Latest accepted provider snapshots, conditional-pull baselines, pending captures, and explicit pins are protected. Preview with `docker compose exec app apsis snapshots-prune --dry-run`; inspect scheduling with `apsis snapshots-status`. Expiration metadata and all PostgreSQL source/orbital history remain retained.

Provider responses are retained under the Git-ignored `data/raw/` directory before parsing or OMM JSON-to-NDJSON conversion. Payloads are content-addressed by SHA-256; each capture has a JSON manifest alongside it:

```text
data/raw/
  omm-active/
    <sha256>.json
    <capture-time>-<sha256>.manifest.json
  satcat/
    <sha256>.csv
    <capture-time>-<sha256>.manifest.json
  gcat/
    <sha256>.tsv
    <capture-time>-<sha256>.manifest.json
  gcat-extended/...
  satcat-owners/...html
  satcat-sites/...html
  gcat-orgs/...tsv
```

Manifests retain provider, import kind, source label, URL when known, response hash and size, capture/snapshot timestamps, HTTP validators, pull-run ID, and validation outcome. Existing local files are explicitly marked `existing-local`; unknown fetch times are omitted instead of inferred. Duplicate payloads share one file, while capture manifests retain their own metadata. Raw snapshots remain outside Git, Docker build contexts, and the embedded browser assets.

Compose sets `APSIS_SNAPSHOT_DIR=/snapshots`; native commands can set that environment variable or pass `--snapshot-dir data/raw` to `pull`. Scheduled pulls use the same archive. An archive write failure stops the import and preserves the temporary download for recovery. Rejected responses remain archived for diagnosis, with their validation error. HTTP 304 reuses an existing verified raw payload instead of writing an empty response; if raw bytes are missing, the next eligible request obtains a full body.

Seed any database from the local archive without contacting providers:

```sh
docker compose exec app apsis seed
# Only one provider:
docker compose exec app apsis seed --provider satcat
# Native Go invocation, with DATABASE_URL configured:
go run ./cmd/apsis seed --snapshot-dir data/raw
```

The seed command checks all selected payload sizes and SHA-256 hashes before importing any file. Accepted snapshots import in snapshot/capture-time order; rejected or interrupted (`pending`) captures are reported and skipped. Repeating a seed is idempotent. Imports are atomic per snapshot, not one transaction across the whole bundle. Orbital history and source facts are reconstructed from the archive; operator review decisions and scheduler state are not raw data and are not restored by seeding. For testing, point `DATABASE_URL` at a disposable database. Seeding adds/deduplicates source data and does not truncate tables.

The original `data/celestrak-active.response` and `.ndjson` files remain available. Raw OMM arrays can also be imported directly:

```sh
docker compose exec app apsis import --kind omm-json \
  --file /data/celestrak-active.response --source celestrak-active-local
```

For migration from earlier builds that discarded response bodies, an explicit one-time recovery is available:

```sh
docker compose exec app apsis pull --provider all --backfill-snapshots
```

This captures only providers with no verified archive, skips providers already present, and still respects provider failure pauses and serialization. Because it is an explicit missing-file recovery, it can make one request before the usual refresh interval; do not use it as a periodic refresh command. It records the request so subsequent normal pulls honor their usual floors from that time. The scheduler never uses this exception. Future normal pulls retain raw bodies automatically.

## Exploring the catalog

Search by name or NORAD ID, select an object from the list or globe, and inspect its orbital elements and enrichment. The existing layout is retained; additional information is disclosed within the inspector.

- **Filters:** one button reveals object type, element age, country/ownership, owner/operator, operational status, and launch-year controls. Removable chips show active filters. Globe visibility and the search list use the same filters; search further narrows the list. Type conflicts retain every confirmed classification, so an object can match several types. Missing classifications appear as Unknown. An inspected object remains selected when hidden by a filter, with an explanatory note.
- **Freshness:** the prominent element age is relative to simulation time. Hover, focus, or tap the `(i)` beside **Elset age** for age at current UTC, threshold definitions, and the simulation-time distinction, including during historical playback. Defaults are fresh through 72 hours, aging through 336 hours, and stale beyond that; future epochs are reported separately. Set `APSIS_FRESH_HOURS` and `APSIS_STALE_HOURS` during deployment to change these application heuristics. These labels are not accuracy guarantees. Filters always use the latest elements at current UTC.
- **Orbital history:** expand **Orbital history & sources**, then choose **Visualize at epoch**. The selected object's previous element set is propagated at its epoch and simulation pauses. Other objects retain their latest elements. The inspector identifies historical mode; enrichment remains current. **Return to latest elements** or selecting another object restores the previous simulation time and pause state. Element sets with multiple source observations are grouped together, and distinct same-epoch revisions remain selectable.
- **Enrichment age:** snapshot age and import age are distinct. The overview reports the oldest contributing snapshot; source details retain exact snapshot, import, and fetch times. Old source facts are not silently presented as current observations.
- **Propagation failures:** failed points are hidden and counted. The selected object's inspector explains the model's error, including decay or invalid elements. It does not silently substitute a different orbit.

Positions update once a second. Pause, Now, Snapshot epoch, and Reset view remain available. Historical positions are estimates from the selected elements, not measured tracks.

## Imports, source names, and provenance

```sh
docker compose exec app apsis import --kind satcat --file /data/satcat.csv \
  --source celestrak-satcat --observed-at 2026-11-13T00:00:00Z
docker compose exec app apsis import --kind gcat --file /data/satcat.tsv \
  --source gcat-standard --observed-at 2026-11-13T00:00:00Z
```

Use the snapshot's actual timestamp, and stable source labels for successive snapshots. Omitted enrichment timestamps default to import time. Imports do not fetch URLs. Repeating a kind/source/file hash is a no-op; malformed input rolls back atomically. Missing records in later snapshots do not imply retirement or deletion.

Supported formats:

| Kind | Local input |
| --- | --- |
| `omm-json` | Raw OMM JSON array, converted in a temporary directory for import; the input file stays unchanged. |
| `omm` (default) | OMM NDJSON, one JSON object per line, up to 1 MiB per line; Earth/TEME/UTC/SGP4. Numeric strings are accepted. Naive epochs are interpreted as UTC. |
| `satcat` | Header-based CSV with `NORAD_CAT_ID` and `OBJECT_NAME`; optional columns follow CelesTrak's CSV format. |
| `gcat` | GCAT object-catalog TSV, including `#JCAT` and comment lines. Requires `JCAT`, `Satcat`, `Piece`, `Name`, and `Type`. Payload catalogs and launch lists are different formats. |
| `satcat-owners`, `satcat-sites` | CelesTrak dictionary HTML pages, or CSV with `Code,Name` headers. |
| `gcat-orgs` | GCAT organization TSV with `Code,Name` and optional English/short-name columns. |

Dictionary pulls populate readable ownership, launch-site, operator, state, and manufacturer names. Codes and source namespaces remain intact; missing definitions fall back to the original code. The object inspector displays locally bundled SVG country flags beside SATCAT ownership and GCAT owner-state values. Country-code mappings are source-specific. Organizations, joint ownership, historical or unrecognized codes, and unavailable flags use a neutral globe-on-banner flag; no country is inferred from an organization name. Text labels and original codes remain available. Multiple definitions remain distinguishable in source details. Dictionary attribution includes its source, snapshot timestamp, and file hash. SATCAT ownership codes and GCAT organization codes are separate namespaces. Exact GCAT calendar dates normalize to ISO dates; vague dates and uncertainty remain literal.

Every import retains filename, SHA-256, time, source, and record count. Enrichment additionally retains original column values and row number. The newest snapshot per kind/source/record supplies current enrichment, while old observations remain stored. Enrichment never overwrites OMM elements. OMM history selects the greatest epoch, with insertion order resolving same-epoch revisions. Provider JSON arrays are validated and converted to NDJSON; the pull run records the downloaded response hash, and the orbital import separately records the normalized NDJSON file hash.

## Identity review

Identity matching uses exact identifiers, not names. Conflicting identifiers, ambiguous designators, and GCAT identity/attachment cautions remain review candidates. Review candidates never contribute facts or types unless explicitly approved.

In the inspector's **Identity review** disclosure, expand **Review association**, enter the reviewer and evidence, and approve or reject for the selected object. Approved facts contribute to the overview and filters. Rejected facts remain excluded and auditable. Approved source cards allow changing the decision. **Decision history** displays all prior decisions.

CLI equivalents support explicit reassignment to an existing object:

```sh
docker compose exec app apsis enrichment-review
docker compose exec app apsis review --observation 123 --object 25544 \
  --action approve --reviewer 'Operator name' --reason 'Evidence supporting this association'
docker compose exec app apsis review-history --observation 123
```

Decisions are append-only and tied to immutable observation IDs. A new source revision requires a new decision; older evidence is not silently carried forward. Superseded observations cannot receive new decisions. Rejection excludes the observation as a whole; subsequent explicit approval can associate it with another object. API writes require same-origin JSON requests, and server-side validation limits attribution and reason sizes. No arbitrary provider/network control is exposed through the browser.

## Deployment-configured ingestion

Scheduling is disabled when `APSIS_SCHEDULE_FILE` is unset, including the default Compose deployment. Enable it explicitly:

```sh
docker compose -f compose.yaml -f compose.scheduled.yaml up --build -d
```

The override mounts [deploy/schedules.json](deploy/schedules.json) read-only and supplies its path to the Go process. Edit the JSON before deploying, then recreate the app to apply it. Actual intervals and maximum transient-error backoff are consumed from this deployment file; there is no hardcoded running schedule. Unknown providers, duplicate entries, unknown fields, and unsafe durations fail startup.

| Provider | Shipped interval | Enforced request floor | Basis |
| --- | --- | --- | --- |
| `supgp-iss` | 2 hours | 2 hours | CelesTrak requests a two-hour floor for SupGP. |
| `supgp-gps` | 24 hours | 2 hours | Daily almanac-derived product; conservative default with the SupGP request floor. |
| `supgp-starlink`, `supgp-css` | 2 hours | 2 hours | Configurable default respecting the SupGP floor. |
| `supgp-planet`, `supgp-intelsat`, `supgp-telesat` | 6 hours | 2 hours | Conservative configurable default. |
| `supgp-glonass` | 24 hours | 2 hours | Conservative default for rapid-ephemeris-derived solutions. |
| All `omm-*` providers | 2 hours | 2 hours | CelesTrak documents GP updates every two hours. |
| `launches-upcoming`, `launches-recent` | 6 hours | 1 hour per feed | Conservative application policy below LL2’s anonymous 15 requests/hour limit; shared locking and failure pause. |
| `socrates` | 12 hours | 12 hours | Conservative interval above the documented 10–11 hour update cadence. |
| `satcat` | 24 hours | 12 hours | CelesTrak describes manual updates once or twice daily; default checks once daily. |
| `gcat`, `gcat-extended` | 24 hours | 24 hours | Conservative application policy; GCAT does not publish a numerical polling limit in the referenced documentation. |
| Code dictionaries | 168 hours | 24 hours | Conservative application policy for slowly changing reference tables; not a claimed provider rate limit. |

[CelesTrak's usage policy](https://celestrak.org/usage-policy.php) asks clients to download once per update and stop after HTTP errors. [GCAT documentation](https://planet4589.org/space/gcat/) describes its catalog releases and data updates. Safety floors protect both explicit and scheduled pulls; they are distinct from deployment-selected intervals.

The Go process stores next-run times, failures, pause state, and execution history in PostgreSQL. It claims due work before requesting it, and provider locks serialize manual and scheduled pulls. Initial configuration waits one interval unless an existing pull is already due; restarts do not trigger an immediate download loop. Conditional requests reuse ETag/Last-Modified validators. HTTP 304 means unchanged; identical bodies are deduplicated. Each request has a three-minute timeout and a 128 MiB response limit, with redirects and immediate retries disabled.

Network/transport failures back off exponentially, bounded by configured `max_backoff`. HTTP errors and validation failures pause the provider for human investigation. `Retry-After` is honored and can extend the normal next-run time. Failures leave the last successful catalog intact. Resuming never bypasses the provider floor or Retry-After:

```sh
docker compose exec app apsis pull-status
docker compose exec app apsis schedule-status
docker compose exec app apsis schedule-resume --provider gcat
```

Provider attempts retain URL, timestamps, HTTP status, validators, downloaded file hash, import association, and outcome. Raw responses are archived in `data/raw` before validation; malformed inputs are marked rejected and retained across container recreation. A temporary copy may also be retained at the path printed in an error. An interrupted process can leave an attempt marked `running`, but its database lock is released and later imports deduplicate committed data. Resume only after investigating the failure. Logs report scheduled failures and whether the provider is paused.

## API

- `GET /api/health`: database readiness.
- `GET /api/settings`: deployment freshness thresholds.
- `GET /api/catalog`: latest normalized OMM, confirmed type set, filter facets, and import timestamp.
- `GET /api/filter-labels`: readable country/ownership and owner/operator filter labels from local dictionaries.
- `GET /api/objects/{id}/history`: stable element IDs and all orbital-source observations.
- `GET /api/objects/{id}/enrichment`: source observations, resolved code definitions, decisions, and provenance.
- `POST /api/reviews`: administrator-only approve/reject decision, attributed to the signed-in user; requires a CSRF token.
- `GET /api/reviews/{observation_id}`: decision audit history.
- `GET /api/auth/me`: current account and CSRF token, or an anonymous session.
- `POST /api/auth/login`, `POST /api/auth/logout`, `POST /api/auth/password`: local session and password management.
- `GET /api/profile`, `PATCH /api/profile`: private personal details for the signed-in user.
- `GET /api/admin/users`, `GET /api/admin/users/{id}`, `POST /api/admin/users`, `PATCH /api/admin/users/{id}`, `DELETE /api/admin/users/{id}`: administrator-only account lifecycle management.

## Verification

Use the existing Go and browser checks; no additional testing framework is introduced in this feature pass.

```sh
go test ./...
go vet ./...
# Against a disposable database only; integration checks truncate its tables:
APSIS_TEST_DATABASE_URL='postgres://…' go test ./... -v
```

The existing `web/scripts/browser-smoke.cjs` checks the real catalog; `web/scripts/enrichment-smoke.cjs` exercises synthetic source conflicts, missing data, filters, historical element selection, authenticated review decisions, readable codes, and mobile width in an isolated database. Provision its disposable fixture administrator (`browser-admin`, password `browser fixture administrator password`) first, or supply `APSIS_TEST_USERNAME` and `APSIS_TEST_PASSWORD`. Never create that fixture account in a real deployment. `web/scripts/accounts-smoke.cjs` uses a fresh disposable instance with that administrator to verify profile persistence/privacy, account creation and editing, forced password changes, disable/enable/delete, sessions, role enforcement, and mobile layout. These use Chromium and block external page requests. Synthetic fixtures under `internal/catalog/testdata/` are solely for verification and must not be imported into a real catalog. See [account setup and security](docs/accounts.md) for the first administrator, recovery, deployment settings, and authentication tests.

Format references: [SATCAT](https://celestrak.org/satcat/satcat-format.php), [GCAT object columns](https://planet4589.org/space/gcat/web/cat/cols.html), [GCAT organizations](https://planet4589.org/space/gcat/web/orgs/index.html), [CesiumWidget](https://cesium.com/learn/cesiumjs/ref-doc/CesiumWidget.html), [Satellite.js](https://github.com/shashwatak/satellite-js). GCAT data attribution: J. McDowell, General Catalog of Artificial Space Objects, planet4589.org/space/gcat.

Country flag artwork: [flag-icons](https://github.com/lipis/flag-icons), MIT license by Panayiotis Lipiridis. SVGs and the license are bundled locally under `/flags/`; no flag CDN requests are made.

### Local Earth backdrop

The globe uses a bundled 4096×2048 [NASA Blue Marble: Next Generation](https://science.nasa.gov/earth/earth-observatory/blue-marble-next-generation/base-map/) JPEG (681 KiB). Credit: NASA Earth Observatory / Reto Stöckli (NASA GSFC), served by NASA GIBS. The original image and acquisition metadata, including its source URL and SHA-256, live in `web/public/earth/`. Vite copies them into the Go executable; builds and normal operation do not fetch imagery. This is a static composite, with an ellipsoid surface and a subtle atmospheric rim. Camera-facing lighting keeps the backdrop readable; it does not represent the current day/night boundary.

Camera altitude is limited to 5,000–100,000 km above the ellipsoid, including while tilted. Reset view returns to 23,000 km. These orbital viewing distances avoid exposing detail beyond the texture's resolution. Imagery loads independently of the catalog; if the image is unavailable, points still render over the plain globe. The image adds a small initial download and GPU texture memory, without changing browser-side orbital propagation.

### Orbital history, places, and changes

Open **Orbital history & sources** in the object inspector to chart retained mean perigee, apogee, inclination, or period. Click the chart, move the keyboard-accessible element-set slider, or use a source observation's epoch button to visualize that retained set. Playback pauses at its epoch; **Return to latest elements** restores the prior simulation time and pause state. Enrichment and other objects continue to use current catalog records. Same-epoch revisions are retained separately. Additional imported snapshots are needed to build trends; history is not fabricated from a single element set.

Open the **Analysis** tab and choose **Place-based passes**. Pick a point on Earth or enter latitude, longitude, and observer ellipsoid height. Set the UTC start, a 1/6/24-hour window, and minimum elevation. **Use simulation time** is useful for studying a snapshot near its epoch. The search can use the current Explore filters (including text search and orbit classes) or an explicitly selected object. Latest elements and inputs are frozen when the calculation starts. A separate worker keeps the visualization responsive and can be canceled. Results show UTC boundaries, duration, maximum elevation, and the element epoch. Choose **Show on globe** on a pass to return to Explore, pause at its peak, and draw its ground track; **Clear ground track** removes the overlay. Results are ordered by start time and limited to the earliest 200, with full totals and failed-object counts.

Pass searches sample at 30-second intervals and refine detected crossings and maxima. Very short passes can be missed. Visibility is geometric, without terrain, atmospheric refraction, sunlight, weather, or sensor coverage constraints. Clipped passes are marked as continuing across the search-window boundary. Elements outside the configured stale-hours threshold anywhere in the window are flagged. These are exploratory predictions, not operational tracking guarantees.

Open **Analysis → What changed?** to compare imports during the last day, week, or since the previous digest view on that browser. `GET /api/changes?since=<RFC3339>` supports up to 31 days, defaults to 24 hours, and returns the newest 200 entries plus complete event and baseline counts. Each source is compared with its own preceding snapshot in import order, including the snapshot before the requested window. Initial snapshots establish baselines. Later additions, absences, element revisions, and metadata changes retain both snapshot hashes. Enrichment comparisons use explicit NORAD IDs and exclude cautioned rows; uncertain identity proposals are not merged into digest facts. Absence from a snapshot does not mean deletion or confirmed decay. Element changes are not automatically classified as maneuvers. Digest requests never initiate provider pulls.

Targeted checks for these features use the existing tools: run `node scripts/analysis-calculations.cjs` from `web/` after `npm ci`; run `web/scripts/analysis-smoke.cjs` with Playwright, `APSIS_URL`, and optionally `APSIS_ARTIFACTS` against a seeded local instance. The browser check uses a browser-only history fixture if the seed has only one epoch, and never changes stored records. `TestChangesIntegration` uses only `APSIS_TEST_DATABASE_URL`, which must point to a disposable database because integration tests truncate its tables.

### Orbit colors and visibility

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

### Appearance

Use the header's **sun / moon** button (sun switches to light mode; moon switches to dark mode) to switch themes. On first use, Apsis follows the browser's system color preference. An explicit choice is saved on that browser and synchronized across open tabs; if browser storage is unavailable, switching still works for the session. Light mode styles the application panels, forms, charts, tooltips, and metadata while retaining a dark orbital canvas for imagery and point contrast. The wording describes the catalog and source snapshots without implying that provider ingestion is offline or that every displayed position is a live observation. Historical source names and provenance remain unchanged.


### Explore and Analysis workspaces

The header separates **Explore**, the globe/catalog/inspector, from **Analysis**, a full-width workspace with **Orbital history**, **Place-based passes**, and **What changed?** tools. Keyboard arrows, Home, and End operate the primary tabs. Navigation uses `#explore`, `#analysis/history`, `#analysis/passes`, and `#analysis/changes`; browser Back/Forward works without remounting the globe. Direct links open the chosen tool. Tool forms, results, per-view scroll positions, Explore filters, camera, selection, simulation time, and pause state survive tab switches during the page session. A running simulation continues advancing; the globe's render loop is suspended while Analysis is visible and resized/resumed on return.

Use **Analyze this** or **Open full history** in the inspector to open that object's retained history. The workspace adds object search independent of Explore filters, UTC date ranges, a larger metric chart, an epoch preview slider, and a source/provenance table. Previewing an epoch leaves Explore unchanged until **Show epoch on globe** is chosen. The compact inspector chart and historical-element restore control remain available in Explore.

**Analyze filtered catalog** opens pass analysis with the Explore filter scope. **Find passes** in the inspector carries an individual object, including when it falls outside the current filter scope. **Pick on globe** temporarily opens Explore with an explicit picking/cancel banner, then returns the location to the pass form. Results use a wider table; **Show on globe** focuses the selected object at its peak and draws the ground track. Returning to Analysis preserves the results. Other Show-on-globe actions also retain active filters, so an object excluded by them is identified by the inspector's existing hidden-selection notice.

The change digest now uses the full Analysis workspace; its object actions return to Explore. Analysis context identifies the Explore scope, selected object, and simulation time. Drafts remain in memory for the current page session. This milestone does not add accounts, durable saved analyses, or alerts.

### Investigations: capture, export, and reproduce

Expand **Investigation · capture and export your work** in Analysis. Give the investigation a title and notes, then **Capture current analysis** after loading history, completing a pass search, or loading the change digest. **Export JSON** keeps the investigation as a versioned `.apsis.json` file; **Import JSON** reopens it. Multiple investigations and up to ten runs per investigation can be kept in the current tab. Export before reloading—the browser session is not an account-backed save store.

**Reopen captured view** displays embedded evidence. **Reproduce run** uses the captured elements/data; passes are recomputed and checked against the stored output. **Rerun with latest** explicitly reads current data and adds a separate derived run, preserving the original. Pass windows remain at their captured UTC times. Day/week digest windows advance to now. Titles, notes, run timestamps, filter queries, object IDs, normalized elements, source hashes, and result summaries travel with the export. Files are validated, limited to 64 MiB, and never uploaded as public saved records. See [the v1 format and reproduction details](docs/investigations.md).

### Earth-centric SSA suite and public context feeds

Analysis is organized into **Evidence & investigation**, **Earth-orbit SSA**, **Observation & access**, and **Catalog intelligence**. Added tools cover nominal close approaches and published reports, decay trends, orbital discontinuities, space-weather context, optical observation windows, sampled regional access, fleet/plane grouping, launch families, related objects, and source agreement/briefings. Each supports investigation capture, frozen-evidence reproduction, and explicit latest-data reruns. Desktop uses grouped navigation; mobile uses a categorized selector.

Public **SOCRATES Plus**, **NOAA Kp**, and **NOAA F10.7** feeds now use the existing archived, locked ingestion pipeline. Deployment schedules are configured in `deploy/schedules.json` (12h / 3h / 24h). Default non-scheduled development still contacts no providers. Analysis reads retained data only. Raw responses stay under ignored `data/raw`; normalized observations and source metadata are retained in PostgreSQL. SOCRATES maximum-model probability is explicitly distinct from covariance-based collision probability, and Apsis's own OMM screening computes no Pc. Space-Track authentication and native CDM ingestion remain deferred pending an approved access model. See [Earth-SSA methods, limits, source formats and recovery](docs/earth-ssa.md).

### Workbench interface

The interface follows the Workbench style direction: blue actions, slate surfaces, compact, underlined workspace tabs, 16 px base text, supporting text at least 14 px, balanced spacing, and aligned numeric values. Light and dark palettes use the same hierarchy. Explore/Analysis tabs and desktop analysis groups remain visible. Supporting sections use labeled Show/Hide controls instead of small disclosure arrows. Existing system and saved theme preferences remain supported. The original candidate [stylebooks](docs/stylebooks/index.html) remain available for reference.


## Launch tracking

Analysis → Catalog intelligence → **Launch tracking** shows upcoming and recent Earth-origin orbital launches using [The Space Devs’ Launch Library 2](https://ll.thespacedevs.com/docs/). The 2.3.0 normal-mode adapter imports the nearest 100 upcoming and latest 100 previous launches, excludes suborbital launches in the query, and never follows pagination. This is a bounded operational window, not a complete launch history. The provider’s total and pagination indicator remain in frozen source evidence. Known non-Earth launch origins are excluded; unknown origins remain unknown. Earth-origin missions can have non-Earth destinations, shown separately as mission context.

Published NET (“no earlier than”), date precision, windows, status, provider, vehicle, site, mission and target orbit remain source-reported. Do not interpret estimated dates as confirmed liftoff times. Search and date/view filters operate on retained snapshots. Changes compare NET, windows, precision and status against the most recent differing retained observation of the same LL2 UUID, with both file hashes and the earlier snapshot timestamp. Without a previous observation, schedule change is unknown. Absence from a later bounded page does not prove cancellation. Raw responses and normalized snapshot history remain retained.

Catalog links require an exact `YYYY-NNN` LL2 launch designator and the corresponding catalog `OBJECT_ID` prefix. Names, operators and dates never create identity matches. Missing associations can reflect cataloging delay or missing elements. The existing **Launch families** analysis remains available for exploring cataloged payloads, stages and debris. Launch tracking can capture, export and reproduce investigations without provider requests, including when no orbital catalog is loaded.

Deployment intervals live in `deploy/schedules.json`, defaulting to six hours per feed. The one-hour request floor per feed is Apsis policy, not a claimed LL2 requirement; the [documented anonymous limit](https://ll.thespacedevs.com/docs/) is 15 requests/hour. Manual, scheduled, replica and backfill calls share persisted floors; launch feeds share a database lock and pause after an HTTP/validation failure. `Retry-After` is honored. Other programs sharing your public IP also consume the provider quota. Requests are conditional when validators are available. Browsing never pulls providers, and default development remains offline.

Explicit production seed (raw captures are saved under ignored `data/raw/launches-*`):

```sh
docker compose exec app apsis pull --provider launches-upcoming
docker compose exec app apsis pull --provider launches-recent
```

Offline seed/testing accepts LL2 page JSON through the same importer:

```sh
docker compose exec app apsis import --kind ll2 --file /data/launches.json --source tsd-launches-upcoming
```

Synthetic offline fixture: `internal/catalog/testdata/launches.json`. Schema and API formats: [official LL2 OpenAPI schema](https://ll.thespacedevs.com/2.3.0/schema/). No API key or Space-Track credentials are involved.

## Public information and contact

Workspace footer links open a separate tab to preserve in-memory investigations. The compact footer links to `/about`, `/sources`, `/methods`, `/contact` and `/privacy`. These public pages use a separate Vite entry and do not load Cesium, workers, the catalog or workspace account controls. Both entries are embedded in the Go executable.

Contact is direct email only: **apsis_support@ctrlplane.net**. Support and data-correction links open the visitor's email application. There is no contact form, submission endpoint, contact-data storage, SMTP client, mail credential configuration or automated outbound mail. A future SMTP integration requires a separately chosen provider. The Privacy page describes direct correspondence and existing account, session and audit retention.

## Lifecycle and reentry

Analysis → Earth-orbit SSA → **Lifecycle & reentry** combines source-reported SATCAT/GCAT events, preserved date uncertainty and disagreements, and a configurable low-perigee watch. Source-only objects remain visible even without GP elements. Stale elements and identity-review rows stay separate. Matched, dated Earth terminal reports suppress watch entries independently of report date filters. New Decay trends runs include lifecycle source context, and matched objects link directly to their retained trends.

No new upstream feed, credentials or schedule is introduced. Existing raw snapshots and imports supply the evidence. Investigations freeze the derived reports with raw source hashes and relevant orbital records for offline reproduction. See [lifecycle methods, coverage and limits](docs/earth-ssa.md#lifecycle-and-reentry-tracking).


## GP–SupGP comparison

Analysis → Evidence & investigation → **GP–SupGP comparison** compares two explicitly selected retained solutions at identical UTC instants using Satellite.js SGP4 in TEME. Public CelesTrak feeds include ISS (`ISS-E`), GPS almanac (`GPS-A`), Starlink (`SpaceX-E`), Planet (`Planet-E`), GLONASS (`GLONASS-RE`), CSS (`CSS-E`), Intelsat (`Intelsat-E`) and Telesat (`Telesat-E`). Downloads use CSV/OMM, as requested by CelesTrak’s usage policy updated November 16, 2026. JSON/OMM snapshots remain supported for offline import and replay. All feeds enforce a two-hour request floor. Deployment intervals in `deploy/schedules.json` are two hours for ISS, CSS and Starlink; six hours for Planet, Intelsat and Telesat; and 24 hours for GPS and GLONASS. These are conservative application defaults, not claims about each provider’s publication cadence. Only the feeds listed in deployment configuration are scheduled. No authenticated Space-Track access is used. Ordinary development and browser analysis never contact providers.

SupGP imports use `--kind supgp` and remain in the analysis snapshot store, separate from `objects`, `elements` and GP history. They cannot change Explore's default GP solution or add unmatched objects to the globe. Raw CSV or JSON responses are archived in ignored `data/raw/supgp-*`; normalized source metadata, source observations, same-epoch revisions and all prior snapshots remain retained. A source failure stops the shared CelesTrak family for human investigation; explicit resume and request floors still apply.

Choose an object, GP history entry, SupGP source/variant, UTC start, 1/6/24-hour window and 15/30/60/300-second sample interval. The selector returns the newest 200 distinct SupGP solutions per catalog ID and discloses truncation; all database history remains stored. Repeated identical solutions show their latest source observation. The default supplemental choice prefers nominal solutions in the newest import, nearest the requested start. Names never establish identity: catalog IDs must agree, and supplied international designators must be valid and compatible. Conflicts stop the calculation. Missing SupGP coverage is reported explicitly.

Metrics are start separation, arithmetic sample RMS, sampled maximum/time, and signed radial/along-track/cross-track components in the GP orbital basis, for SupGP minus GP. Failed samples are counted and excluded from metrics. The table shows up to 200 samples spanning the entire window and including the sampled maximum; every successful sample contributes to statistics. Source-provided fit RMS is shown literally, with no assumed units, and is not confused with the calculated trajectory-separation RMS. Neither quantity is covariance, collision probability or independently measured position error.

Optional explicit `VALID_FROM`, `VALID_TO` and `MANEUVER_TIME` metadata are honored when provided in imported OMM records. These are supported metadata keys, not a claim that the configured public feeds publish them. Out-of-validity windows require an explicit extrapolation choice; a declared maneuver cannot be crossed by one run, and a `[PM]` variant cannot be used before its declared transition. Missing boundaries remain Unknown; epoch offsets report forward/backward propagation and never establish validity. No fit span or maneuver date is invented from adjacent epochs or a name marker. SGP4-XP/unsupported frames and models are rejected.

Investigations embed the chosen GP record and selected SupGP solution with element hashes, the GP imported-snapshot hash and the supplemental raw-source hash. Original GP HTTP responses remain archived and linked through pull records. They reproduce without a catalog or provider requests. Editing comparison controls and running reads retained data again. Rerun with latest refreshes GP and the captured supplemental source/variant, selecting the nearest-epoch solution in its newest import; it does not silently switch to another source or maneuver variant. The normalized selected-evidence hash is distinct from the raw source snapshot hash carried by the solution.

Explicit production seed:

```sh
docker compose exec app apsis pull --provider supgp-iss
docker compose exec app apsis pull --provider supgp-gps
docker compose exec app apsis pull --provider supgp-starlink
docker compose exec app apsis pull --provider supgp-intelsat
```

Offline import:

```sh
docker compose exec app apsis import --kind supgp --file /data/supplemental.json --source celestrak-supgp-iss-e
```

References: [CelesTrak SupGP](https://celestrak.org/NORAD/elements/supplemental/), [documented queries](https://celestrak.org/NORAD/documentation/sup-gp-queries.php), [usage policy](https://celestrak.org/usage-policy.php). The comparison measures source disagreement; evaluating actual accuracy requires suitable independent reference data.

## Reusable places and regions

Signed-in analysts can manage a private library in **Investigations → Saved places & regions** and reuse it in passes, observation planning and regional access. Loading copies coordinates into the current tool; saved investigation evidence remains frozen. See [saved locations](docs/saved-locations.md) for geometry limits, ownership, revision checks and API details.

## Watchlists and in-app alerts

Signed-in users can configure private watchlists and rules under **Investigations → Watchlists & alerts**. The Go backend evaluates retained public SOCRATES reports, low mean perigee and same-source mean-element changes using durable PostgreSQL jobs, with no browser or provider access needed. Compose consumes `deploy/alerts.json`; alert records retain evidence and have separate read/acknowledgment state. See [alert behavior, deployment and limitations](docs/alerts.md).

## Cross-run investigation comparisons

**Investigations → Compare captured runs** compares inputs, source evidence, recorded metrics and exact result rows across open investigations. Compatible numeric metrics show descriptive B − A deltas; mismatched contexts keep their captured values without deltas. Comparisons use frozen evidence in a cancellable browser worker, with no source queries or saved-document changes. See [comparison methods and limits](docs/run-comparisons.md).
