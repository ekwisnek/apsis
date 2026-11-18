# Data ingestion and provenance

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
| `gfz-kp`, `noaa-alerts` | Raw GFZ Kp JSON or NOAA SWPC bulletin arrays; see [historical weather](../earth-ssa/README.md#decay-changes-and-weather). |
| `satnogs-satellites`, `satnogs-transmitters` | Complete public SatNOGS JSON arrays; source-specific adapted dataset with CC BY-SA 4.0 attribution. See [SatNOGS](../satnogs/README.md). |
| `supgp` | Supplemental OMM CSV or JSON arrays; retained separately for comparisons. See [SupGP](../supgp/README.md). |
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

The override mounts [deploy/schedules.json](../../deploy/schedules.json) read-only and supplies its path to the Go process. Edit the JSON before deploying, then recreate the app to apply it. Actual intervals and maximum transient-error backoff are consumed from this deployment file; there is no hardcoded running schedule. Unknown providers, duplicate entries, unknown fields, and unsafe durations fail startup.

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


## Format references and attribution

[SATCAT](https://celestrak.org/satcat/satcat-format.php), [GCAT object columns](https://planet4589.org/space/gcat/web/cat/cols.html), [GCAT organizations](https://planet4589.org/space/gcat/web/orgs/index.html), [CesiumWidget](https://cesium.com/learn/cesiumjs/ref-doc/CesiumWidget.html), [Satellite.js](https://github.com/shashwatak/satellite-js). GCAT data attribution: J. McDowell, General Catalog of Artificial Space Objects, planet4589.org/space/gcat.
