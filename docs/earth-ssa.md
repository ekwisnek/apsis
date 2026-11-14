# Earth-centric SSA and analysis

Apsis keeps Earth-orbit exploration separate from analysis. The expanded workspace groups thirteen tools into four categories; it does not add Moon, planetary, asteroid, or interplanetary tracking.

| Category | Tools | Basis |
|---|---|---|
| Evidence & investigation | Orbital history, What changed?, Sources & briefing | Retained elements, import comparisons, confirmed/unconfirmed enrichment and source disagreement |
| Earth-orbit SSA | Close approaches, Decay trends, Orbital changes, Space weather | Nominal SGP4 geometry, element history, and explicitly sourced external observations/reports |
| Observation & access | Place-based passes, Observation planner, Regional access | Geometric visibility, approximate lighting, and sampled site access |
| Catalog intelligence | Fleets & planes, Launch families, Related objects | Confirmed group facets, launch identifiers, and labeled orbital-similarity heuristics |

All new analyses use a separate worker, support cancellation, and capture frozen evidence in the investigation format. Import/export and reproduction do not need current catalog/history/provider data. Latest reruns explicitly refresh current catalog/history and, when selected, retained provider feeds. Browser analysis requests never contact providers directly.

## Public sources

| Provider | Data | Schedule in deploy/schedules.json | Application minimum |
|---|---|---|---|
| `socrates` | CelesTrak SOCRATES Plus raw CSV conjunction reports | 8 hours | 8 hours |
| `noaa-kp` | NOAA SWPC observed planetary Kp | 3 hours | 3 hours |
| `noaa-f107` | NOAA SWPC F10.7 radio flux observations | 24 hours | 24 hours |

SOCRATES describes three runs daily. NOAA floors are conservative application policies appropriate to the observation products, not claims of published NOAA API rate limits. Intervals remain deployment configuration, and all providers share the existing persisted claims, provider locks, conditional HTTP requests, failure pauses, and raw archive. Default Compose without the scheduling override still makes no upstream requests.

Explicit pulls:

```sh
docker compose exec app apsis pull --provider socrates
docker compose exec app apsis pull --provider noaa-kp
docker compose exec app apsis pull --provider noaa-f107
```

Exact responses and manifests are retained under ignored `data/raw/<provider>/`. Atomic normalized imports use `enrichment_imports` for source provenance and `analysis_rows` for report/observation data. Repeat imports deduplicate. `GET /api/ssa-data?kind=weather` returns latest retained snapshots per source; `kind=conjunctions&object=25544` filters the latest report snapshots by either object ID. Each source includes its original hash, URL, snapshot/import times, full snapshot row count, returned subset, and a 10,000-row response limit. Earlier raw/normalized imports remain retained. The current UI uses the latest feed snapshots, not a merged historical space-weather archive.

A parser update can revalidate an archived response without another network request:

```sh
docker compose exec app apsis snapshot-revalidate --manifest /snapshots/PROVIDER/CAPTURE.manifest.json
```

This verifies size/hash, imports atomically, and marks the manifest accepted. The pull record uses `revalidated` and retains its original error for audit. Investigate the failure before resuming its schedule with `apsis schedule-resume --provider PROVIDER`; request floors remain enforced. This recovery was used for the SOCRATES CSV's space-separated UTC timestamps.

## Close approaches and conjunction reports

The geometric tool screens one selected primary against the chosen Apsis catalog scope, excluding itself. The loaded catalog is the data actually available to Apsis, not a complete inventory of every Earth-orbit object. Current default GP ingestion is active objects; published SOCRATES reports can include secondary objects outside that Explore catalog.

Nominal screening uses TEME positions/velocities from Satellite.js, 60-second relative-motion segments, a 25 km curvature-padding heuristic, and local refinement of gated intervals to approximately 1 ms. Consecutive in-threshold segments form one event. The closest 200 events are returned with total and failure counts, epochs, miss distance, relative speed, and maximum element-age context. The search is approximate; multiple minima in one interval can be missed. Propagation failures and stale elements reduce coverage.

No covariance, hard-body radius, collision probability, maneuver recommendation, or safe/unsafe classification is computed from OMM. A zero-result search does not establish safety. **Show encounter** pauses at TCA, uses the captured primary elements, and overlays two frozen computed positions with a connecting line. The general catalog remains current apart from the inspected primary. Clear analysis overlays from the tool or select another Explore object.

Published reports are a separate table filtered to the selected primary and UTC search window. SOCRATES object order does not designate an operationally protected primary. Its `MAX_PROB` is retained as **maximum_probability**, distinct from **collision_probability**. The documented maximum-probability calculation uses assumptions about projected covariance and object size; it is not operator-covariance Pc. SOCRATES also excludes fully operational intra-fleet conjunctions and screens active payloads against the public GP catalog. The table and notes preserve these distinctions.

Data references:

- [SOCRATES methodology](https://celestrak.org/SOCRATES/)
- [SOCRATES CSV fields, units, maximum probability, and coverage](https://celestrak.org/SOCRATES/socrates-format.php)
- [NASA conjunction screening versus collision-risk assessment](https://www.nasa.gov/cara/step-2-close-approach-risk-assessment/)
- [NASA conjunction assessment handbook](https://www.nasa.gov/wp-content/uploads/2024/01/oce-51-nasa-spacecraft-conjunction-assessment.pdf)

## Decay, changes, and weather

Decay analysis computes mean perigee/apogee/period from retained OMM, a descriptive least-squares perigee trend over the selected UTC dates, a configurable low-perigee watch threshold, and confirmed source decay dates when present. Two distinct epochs are required for a slope. It does not predict reentry time or a ground-impact corridor.

Orbital-change analysis propagates consecutive epoch sets to the newer common epoch before measuring position residual. It also flags configurable perigee and inclination changes. Same-epoch revisions are counted separately; the newest retained revision per epoch supplies the trend. A discontinuity is evidence to inspect, not confirmation of a maneuver or breakup. Long observation gaps, drag and fit corrections affect interpretation.

Weather analysis matches Kp and F10.7 independently to element epochs: nearest Kp within three hours, flux within 24 hours. Source observation times are shown. Unmatched values remain blank. Association in time does not establish causation, and no density/drag forecast is computed. Retained NOAA data can be supplemented with normalized JSON arrays:

```json
[{"observed_at":"2026-11-14T00:00:00Z","kp":3.33,"f107_sfu":120.5}]
```

Weather files require time-zone-qualified timestamps and Kp 0–9 and/or F10.7 0–1000 sfu. Files are limited to 8 MiB and 10,000 rows each; up to five source snapshots accompany a run. File SHA-256 hashes are computed over exact uploaded bytes. They are provenance references, not signatures.

## Observation and regional access

Observation planning starts from geometric passes, then samples every ten seconds for a sunlit satellite and an observer below the configurable solar-altitude threshold. It uses Satellite.js's approximate solar coordinates (1950–2050) and a cylindrical Earth shadow. No penumbra, brightness, clouds, refraction, terrain, or guaranteed optical visibility is modeled. Short windows can be missed.

Regional access accepts a single GeoJSON Polygon exterior ring or longitude/latitude array, or vertices selected on the globe. Rings are normalized closed; holes/MultiPolygons are unsupported. Regions crossing the dateline are unwrapped, with a maximum 180° longitude span. A configurable grid and one-minute time samples estimate above-elevation access at each site, counting windows and gaps including search boundaries. This is not sensor imaging coverage. It has no knowledge of field of view, pointing or mission operations. Limits are 100 vertices, 250 sampled sites, and 20 million object/site/time checks; narrow the scope or coarsen the grid when necessary. Tables show up to 200 sites.

## Fleets, launch families, relationships, sources

Fleet analysis uses explicit Explore queries and confirmed owner/operator, country/ownership, or derived orbit-class groups. Approximate plane bins use 10° RAAN and 1° inclination. These bins are not fitted planes and owner groups are not automatically named constellations. Conflicting group facts may contribute an object to multiple groups.

Launch families share the YYYY-NNN portion of recorded designators. Payload, rocket-body and debris counts, orbital spread and member details remain source-backed. Missing designators stay unknown.

Related-object discovery separates shared recorded launch identifiers from inferred orbital similarity. Similarity uses orbital angular-momentum direction and mean-altitude difference under configurable thresholds; it is not proof of shared origin, ownership or mission.

Sources & briefing compares confirmed source facts while retaining unresolved/rejected associations. Conflicts are preserved rather than resolved by majority vote. Its briefing is deterministic, not an LLM response. A real LLM integration, authenticated Space-Track access, watchlists/alerts, and accounts remain separate work.

## Space-Track next

Space-Track CDMs and higher-quality owner/operator ephemerides/covariances are the next data-access integration. They require appropriate access, credential handling, provider terms and explicit normalization of units, frames, object identity, covariance quality and probability method. No credentials or authenticated requests are introduced here. Its [published API guidelines](https://www.space-track.org/documentation) allow bulk CDMs three times daily, eight hours apart, with separate event-specific limits and account-wide request caps.

A normalized conjunction-report interchange already supports manual JSON imports in the analysis tool, or `apsis import --kind cdm --file PATH --source LABEL` into the retained store:

```json
[{"primary_id":25544,"secondary_id":900,"tca":"2026-11-14T01:00:00Z","miss_distance_km":0.25,"relative_speed_km_s":7.1,"collision_probability":0.00001}]
```

This is an explicitly normalized schema with units in field names, not a claim to parse arbitrary native Space-Track or CCSDS CDM formats. Native CDM ingestion is reserved for that authenticated adapter; never infer meters/kilometers, frames, Pc methodology or covariance from an ambiguous upload.

## Validation

Go checks cover SOCRATES units/probability distinctions, NOAA records, normalized reports, malformed snapshots, atomic rollback, idempotency, provenance and migration with retained analysis kinds. Numerical checks in `web/scripts/ssa-calculations.cjs` cover SHA-256 vectors, high-speed encounters between coarse samples, refinement, relative speed, continuous-event grouping, trends/revisions, sunlight/eclipse, dateline regions and access gaps. `web/scripts/ssa-smoke.cjs` checks all ten added tools, public retained data, capture/export/import, reproduction with an empty catalog and no source API reads, mobile navigation, themes and region-pick cancellation. Existing Explore, investigation and workspace regression checks remain applicable.
