# Earth-centric SSA and analysis

Apsis keeps Earth-orbit exploration separate from analysis. The expanded workspace groups sixteen tools into four categories; it does not add Moon, planetary, asteroid, or interplanetary tracking.

| Category | Tools | Basis |
|---|---|---|
| Evidence & investigation | Orbital history, What changed?, Sources & briefing, GP–SupGP comparison | Retained elements, import comparisons, confirmed/unconfirmed enrichment and source disagreement |
| Earth-orbit SSA | Close approaches, Lifecycle & reentry, Decay trends, Orbital changes, Space weather | Nominal SGP4 geometry, element history, and explicitly sourced external observations/reports |
| Observation & access | Place-based passes, Observation planner, Regional access | Geometric visibility, approximate lighting, and sampled site access |
| Catalog intelligence | Fleets & planes, Launch tracking, Launch families, Related objects | Confirmed group facets, launch identifiers, and labeled orbital-similarity heuristics |

All new analyses use a separate worker, support cancellation, and capture frozen evidence in the investigation format. Import/export and reproduction do not need current catalog/history/provider data. Latest reruns explicitly refresh current catalog/history and, when selected, retained provider feeds. Browser analysis requests never contact providers directly.

## Public sources

| Provider | Data | Schedule in deploy/schedules.json | Application minimum |
|---|---|---|---|
| `launches-upcoming`, `launches-recent` | Launch Library 2 public orbital launch windows, status and mission context | 6 hours | 1 hour per feed (conservative policy) |
| `socrates` | CelesTrak SOCRATES Plus raw CSV conjunction reports | 12 hours | 12 hours |
| `noaa-kp` | NOAA SWPC observed planetary Kp | 3 hours | 3 hours |
| `noaa-f107` | NOAA SWPC F10.7 radio flux observations | 24 hours | 24 hours |
| `gfz-kp` | GFZ historical Kp, preceding year through yesterday UTC | 24 hours | 24 hours |
| `noaa-alerts` | NOAA SWPC watches, warnings, alerts and summaries | 30 minutes | 15 minutes |

CelesTrak’s current usage policy describes SOCRATES updates every 10–11 hours; Apsis uses a conservative 12-hour interval. NOAA floors are conservative application policies appropriate to the observation products, not claims of published NOAA API rate limits. Intervals remain deployment configuration, and all providers share the existing persisted claims, provider locks, conditional HTTP requests, failure pauses, and raw archive. Default Compose without the scheduling override still makes no upstream requests.

Explicit pulls:

```sh
docker compose exec app apsis pull --provider socrates
docker compose exec app apsis pull --provider noaa-kp
docker compose exec app apsis pull --provider noaa-f107
docker compose exec app apsis pull --provider gfz-kp
docker compose exec app apsis pull --provider noaa-alerts
```

Exact responses and manifests are retained under ignored `data/raw/<provider>/`. Atomic normalized imports use `enrichment_imports` for source provenance and `analysis_rows` for report/observation data. Repeat imports deduplicate. `GET /api/ssa-data?kind=weather&from=YYYY-MM-DD&to=YYYY-MM-DD` reads retained observations and bulletins across imports. Dates are inclusive UTC days, limited to 366 days; omitted bounds default to a preceding-year window ending today. The response includes a 24-hour observation margin for independent nearest-sample matching and older bulletins with explicitly overlapping validity. Same-source/time revisions use the newest import; observations from different sources stay distinct. At most 10,000 rows are returned across groups, with `truncated` disclosed. Each row carries its original `snapshot_sha256`, snapshot/import timestamps and source URL. Group SHA-256 hashes identify the normalized selected evidence, not raw response bytes. All earlier imports remain retained. `kind=conjunctions&object=25544` continues to filter the latest report snapshots by either object ID.

The GFZ query retrieves one bounded year of Kp, rather than the full archive on every pull. It preserves definitive (`def`), preliminary (`pre`) and unavailable status. Null/-1 missing values remain gaps. Older periods can be imported from GFZ JSON downloads using `--kind gfz-kp`; NOAA bulletin archive JSON can use `--kind noaa-alerts`. Scheduled bulletin capture builds history from the feed’s available coverage; it does not claim a complete historical NOAA archive. Empty NOAA bulletin arrays are accepted and never erase earlier events. GFZ’s 24-hour and NOAA bulletin’s 15-minute floors are conservative Apsis policies, not published numerical API quotas. Actual deployment intervals remain in `deploy/schedules.json`.

A parser update can revalidate an archived response without another network request:

```sh
docker compose exec app apsis snapshot-revalidate --manifest /snapshots/PROVIDER/CAPTURE.manifest.json
```

This verifies size/hash, imports atomically, and marks the manifest accepted. The pull record uses `revalidated` and retains its original error for audit. Investigate the failure before resuming its schedule with `apsis schedule-resume --provider PROVIDER`; request floors remain enforced. This recovery was used for the SOCRATES CSV's space-separated UTC timestamps.

## Close approaches and conjunction reports

The geometric tool screens one selected primary against the chosen Apsis catalog scope, excluding itself. The loaded catalog is the data actually available to Apsis, not a complete inventory of every Earth-orbit object. GP ingestion combines selected active, debris-name, rocket-body-name, GEO-zone-plus and analyst queries. This broadens coverage without providing a complete inventory, particularly for inactive LEO payloads. Published SOCRATES reports can still include secondary objects outside that Explore catalog.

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

New **Space weather** runs correlate selected element epochs with retained Kp and F10.7 independently: nearest Kp within three hours and flux within 24 hours, including earlier or later observations. Ties at equal time distance prefer definitive GFZ Kp; source/quality and raw hashes remain visible in the result/evidence. Repeated observations of the same element do not duplicate an epoch; distinct element revisions remain. No gaps are interpolated or filled with zero. Kp times mark the start of three-hour intervals, not instantaneous measurements.

The result includes element context, observed index time series and NOAA bulletin tables. All metrics use the captured data; each table displays at most 200 rows. NOAA bulletins issued on the same UTC day are annotations, including later issuances. Explicit validity intervals are shown separately. Watches/warnings describe expected conditions; alerts report thresholds. A declared interval does not establish that a warning remained active after amendments or cancellation. Full original messages preserve dates and severity that the parser cannot safely normalize. Issue, validity, begin and threshold times stay distinct. These are historical annotations, not a real-time alert service or proof that weather caused an orbital change. No density, drag or operational-impact forecast is computed.

New captures set `inputs.weather_context_version=2`. Earlier captures without this field retain the original weather calculation for reproduction; **Rerun with latest** upgrades to the new method while preserving the old captured run. Source evidence is frozen; reproducing a run never queries providers. Different weather method versions are incompatible for numeric cross-run deltas.

Normalized local observation files remain supported:

```json
[{"observed_at":"2026-11-14T00:00:00Z","kp":3.33,"f107_sfu":120.5}]
```

Weather files require time-zone-qualified timestamps and Kp 0–9 and/or F10.7 0–1000 sfu. Normalized bulletins require `value_kind: "bulletin"`, `issued_at`, `product_id`, `category`, `headline`, and `message`; optional validity/begin/threshold times must be time-zone-qualified. Backend imports of raw NOAA responses use the provider's original JSON format. Files are limited to 8 MiB and 10,000 rows each, with up to five uploaded files and ten combined provider/upload groups in a weather run. File SHA-256 hashes are provenance references, not signatures.

References and attribution: [GFZ data/API and formats](https://kp.gfz.de/en/data), [GFZ JSON semantics](https://kp.gfz.de/app/format/json.txt), [GFZ Kp, CC BY 4.0](https://kp.gfz.de/en/), [NOAA watches, warnings and alerts](https://www.swpc.noaa.gov/products/alerts-watches-and-warnings). GFZ metadata is retained with imported observations; Apsis normalizes times and selects observations for analysis.

## Observation and regional access

Observation planning starts from geometric passes, then samples every ten seconds for a sunlit satellite and an observer below the configurable solar-altitude threshold. It uses Satellite.js's approximate solar coordinates (1950–2050) and a cylindrical Earth shadow. No penumbra, brightness, clouds, refraction, terrain, or guaranteed optical visibility is modeled. Short windows can be missed.

Regional access accepts a single GeoJSON Polygon exterior ring or longitude/latitude array, or vertices selected on the globe. Rings are normalized closed; holes/MultiPolygons are unsupported. Regions crossing the dateline are unwrapped, with a maximum 180° longitude span. A configurable grid and one-minute time samples estimate above-elevation access at each site, counting windows and gaps including search boundaries. This is not sensor imaging coverage. It has no knowledge of field of view, pointing or mission operations. Limits are 100 vertices, 250 sampled sites, and 20 million object/site/time checks; narrow the scope or coarsen the grid when necessary. Tables show up to 200 sites.

## Fleets, launch families, relationships, sources

Fleet analysis uses explicit Explore queries and confirmed owner/operator, country/ownership, or derived orbit-class groups. Approximate plane bins use 10° RAAN and 1° inclination. These bins are not fitted planes and owner groups are not automatically named constellations. Conflicting group facts may contribute an object to multiple groups.

Launch families share the YYYY-NNN portion of recorded designators. Payload, rocket-body and debris counts, orbital spread and member details remain source-backed. Missing designators stay unknown.

Related-object discovery separates shared recorded launch identifiers from inferred orbital similarity. Similarity uses orbital angular-momentum direction and mean-altitude difference under configurable thresholds; it is not proof of shared origin, ownership or mission.

Sources & briefing compares confirmed source facts while retaining unresolved/rejected associations. Conflicts are preserved rather than resolved by majority vote. Its briefing is deterministic, not an LLM response. A real LLM integration remains deferred. [Private watchlists and in-app alerts](../alerts/README.md) monitor retained public data; local accounts scope saved work to its owner.

## NASA ISS ephemeris

Apsis retains the public NASA Johnson Space Center ISS Orbit Ephemeris Message (OEM) as source XML. Pull the `iss-oem` provider explicitly. Apsis enforces a 12-hour minimum between attempts:

```sh
docker compose exec app apsis pull --provider iss-oem
```

In Explore, select ISS (NORAD 25544), expand **NASA ISS trajectory**, and select **Compare with NASA ephemeris**. The result compares the catalog's current GP and a retained nominal ISS SupGP solution when available. It uses published NASA samples over a 90-minute window near the GP epoch, clipped to available coverage. All positions are evaluated at common UTC instants. Cesium rotates the TEME and EME2000 positions to common Earth-fixed axes using its default Earth orientation approximation and treating EME2000 as ICRF. The comparison shows RMS and sampled maximum separation, sample counts, element epochs, NASA issue time and the archive hash. No interpolation, covariance analysis or propagation beyond the retained OEM samples is used. See [NASA ISS trajectory data](https://www.nasa.gov/spot-the-station/).

## Space-Track ingestion

Apsis can pull Space-Track Tracking and Impact Prediction (TIP) reports, current GP, current official SATCAT, and bounded GP history. Add the account email and password to the Git-ignored `.env` file:

```dotenv
SPACE_TRACK_USERNAME='your-sign-in-email'
SPACE_TRACK_PASSWORD='your-space-track-password'
```

Enable the server-only credentials with the opt-in Compose overlay:

```sh
docker compose -f compose.yaml -f compose.scheduled.yaml -f compose.space-track.yaml up -d --build
docker compose exec app apsis pull --provider space-track-tip
```

Include any other overlays used by your deployment. Scheduled pulls run every two hours, with a persisted one-hour request floor. Each query covers TIP messages inserted in the last day. The overlap covers short interruptions. Successful raw captures and normalized reports use the normal retained snapshot pipeline. Space-Track returns an empty list when there are no messages in the query window. The lifecycle view uses the most recent retained message per reported NORAD ID, with predictions shown separately from catalog-reported events. It displays the predicted UTC time, report issuance time, timing uncertainty in minutes, and snapshot provenance. Predictions do not suppress the low-perigee watch.

| Provider | Schedule | Data and use |
| --- | --- | --- |
| `space-track-tip` | Every 2 hours | Reentry predictions issued in the last day, shown in Lifecycle & reentry. |
| `space-track-gp` | Every 6 hours | Latest GP with an epoch within ten days and no decay date. Adds direct 18 SDS elements to the retained orbital catalog. |
| `space-track-satcat` | Daily after 17:00 UTC | Current official SATCAT records. Apsis retains these observations alongside CelesTrak SATCAT and GCAT for comparison and lifecycle evidence. |
| `space-track-gp-history` | On demand | One NORAD ID and up to 31 completed UTC days. Historical-only elements appear in object history and are excluded from current catalog selection, source snapshot changes, and orbital alerts. |

Pull historical elements for an object using a fixed UTC date range:

```sh
docker compose exec app apsis pull --provider space-track-gp-history --object 25544 --from 2026-11-10 --through 2026-11-12
```

A request covered by a retained import returns that import without an upstream query. For a partly overlapping request, use a range of uncovered dates. The GP and GP-history OMM projection retains the standard propagation fields, and raw source archives retain the complete response. Apsis preserves distinct solutions at the same epoch when their normalized fields differ.

Source credit is U.S. Space Command (USSPACECOM), via Space-Track.org. See [sharing and citation guidance](https://www.space-track.org/documentation#odr), [API limits](https://www.space-track.org/documentation#api), and the [TIP field reference](https://www.space-track.org/documents/TIP%20message%20example.pdf).

## Space-Track conjunction reports

Space-Track CDMs and higher-quality owner/operator ephemerides/covariances are the next data-access integration. They require appropriate access, credential handling, provider terms and explicit normalization of units, frames, object identity, covariance quality and probability method. The TIP connector uses a server-side authenticated session. Owner/operator data and CDMs remain outside that connector. Its [published API guidelines](https://www.space-track.org/documentation) allow bulk CDMs three times daily, eight hours apart, with separate event-specific limits and account-wide request caps.

A normalized conjunction-report interchange already supports manual JSON imports in the analysis tool, or `apsis import --kind cdm --file PATH --source LABEL` into the retained store:

```json
[{"primary_id":25544,"secondary_id":900,"tca":"2026-11-14T01:00:00Z","miss_distance_km":0.25,"relative_speed_km_s":7.1,"collision_probability":0.00001}]
```

This is an explicitly normalized schema with units in field names, not a claim to parse arbitrary native Space-Track or CCSDS CDM formats. Native CDM ingestion is reserved for that authenticated adapter; never infer meters/kilometers, frames, Pc methodology or covariance from an ambiguous upload.

## Validation

Go checks cover SOCRATES units/probability distinctions, NOAA records, normalized reports, malformed snapshots, atomic rollback, idempotency, provenance and migration with retained analysis kinds. Numerical checks in `web/scripts/ssa-calculations.cjs` cover SHA-256 vectors, high-speed encounters between coarse samples, refinement, relative speed, continuous-event grouping, trends/revisions, sunlight/eclipse, dateline regions and access gaps. `web/scripts/ssa-smoke.cjs` checks all ten added tools, public retained data, capture/export/import, reproduction with an empty catalog and no source API reads, mobile navigation, themes and region-pick cancellation. Existing Explore, investigation and workspace regression checks remain applicable.

## Launch tracking

The launch-event tool uses retained LL2 2.3.0 pages and source-reported time precision. It compares retained schedule/status changes, exposes exact designator matches to catalog objects, and supports frozen investigation reproduction. See [launch tracking, limits and deployment](../launch-tracking/README.md#launch-tracking). Launch schedules and launch-family analysis remain distinct: a published launch is not a complete list of cataloged objects or proof of orbit insertion.

## Lifecycle and reentry tracking

**Earth-orbit SSA → Lifecycle & reentry** reads retained SATCAT/GCAT observations, optional Space-Track TIP predictions, and retained orbital elements. It does not contact upstream providers. The default report range covers the last 30 UTC calendar days through two days ahead; the low-perigee watch uses captured run UTC independently of the simulation clock and report date filters.

SATCAT decay dates and reported decayed status remain provider reports. GCAT's `DDate` ends a phase, so it is interpreted with `Status` and `Primary`: R is natural reentry, D active deorbit, L landing, LF failed landing, and AR/AL variants identify attached cases. Docking, renaming, explosions, lost tracking, escape, and targeted suborbital codes are not reclassified as Earth reentry. Known non-Earth centers are excluded. Missing centers stay unknown. Original phase/date/status fields are retained and hydrated from existing raw rows, so previously imported snapshots need no new download.

Only unqualified valid calendar days or supported exact timestamps are placed in the report date range. Vague, uncertain (`?`), scheduled (`s`), unsupported and missing dates remain literal in a separate view. A reported day disagreement requires disjoint day sets across different sources for a compatible source-reported identifier or confirmed catalog association. Unknown dates, rejected/review associations, and multiple phases from one source cannot alone establish a source disagreement. Same-day timing differences are not assessed. Source-only objects remain visible without orbital elements or globe actions.

The watch uses positive mean perigee at or below a configurable threshold (default 200 km) with a maximum element age (default 72 hours). Stale low-perigee elements are shown separately; future epochs and invalid/below-surface mean perigees are excluded from the current watch. A matched Earth terminal report with an unqualified date no later than run UTC suppresses its watch entry. When an exact source time is available it is also checked, so a future same-day report does not suppress the watch. Minute-precision times are normalized to the start of that minute; the original precision remains visible in the literal source date. Matched terminal context is retained even outside the report date range so narrowing that range cannot revive a source-reported terminal object. Uncertain terminal reports remain labeled for review rather than becoming dated facts.

`GET /api/lifecycle?from=YYYY-MM-DD&to=YYYY-MM-DD` returns compact derived evidence from the latest observation per source record (including retained phases and manually reviewed identity decisions), with a 10,000-report cap and explicit truncation. It also includes undated/uncertain reports and matched terminal context outside the requested dates. The envelope SHA-256 describes the normalized evidence array; each report carries its original raw snapshot SHA-256, source, record identity and observation timestamp. Raw data and all prior observations stay in the existing stores. Tables show up to 200 rows each.

Lifecycle investigations capture relevant orbital records and derived report evidence, support offline reproduction, and rerun explicitly against latest retained data. Editing lifecycle controls releases the captured evidence pin; Run analysis reloads retained data for the new date/threshold range. The dedicated Reproduce action continues to use the original frozen inputs and evidence. Globe and Decay trends actions are available for matched objects with captured elements. Existing single-object Decay trends adds a source lifecycle table on new runs; older captured decay runs retain their original computation when reproduced.

References: [SATCAT format](https://celestrak.org/satcat/satcat-format.php), [GCAT phase/status semantics](https://planet4589.org/space/gcat/web/intro/phases.html), [GCAT vague dates](https://planet4589.org/space/gcat/web/intro/vague.html). These are reported events and descriptive mean-element trends, not independently confirmed reentries, predicted reentry times, maneuver verification or impact corridors.

## GP–SupGP comparison

The source comparison tool uses explicitly selected retained GP and supplemental solutions. It measures common-time TEME separation and GP-relative radial, along-track and cross-track differences, with full-window sample RMS and maximum. Unknown validity remains unknown; explicit boundaries and maneuver metadata constrain runs. Source fit RMS is distinct from trajectory separation and neither establishes collision probability. See [source isolation, feeds, methods and reproduction](../supgp/README.md#gpsupgp-comparison).
