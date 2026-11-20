# ESA DISCOS enrichment

Apsis uses DISCOSweb API v2 for physical context. The first integration derives coarse mass and size bands; it does not ingest ephemerides, calculate covariance, estimate collision probability or change existing SSA calculations. Original responses and exact source properties remain private. DISCOS does not enter public catalog/filter fusion, SatNOGS downloads, existing analysis inputs or investigation exports.

## Account and deployment

Set `ESA_DISCOS_TOKEN` in the Git-ignored `.env` file. It is the registered account owner's personal access token, sent only by the server in an Authorization Bearer header, with `DiscosWeb-Api-Version: 2`. Browser clients never receive credentials or query ESA. The integration does not provide account sharing, ESA login or a pass-through query endpoint. Base/offline development does not enable ingestion.

After merging and reviewing configuration, enable the token explicitly with the DISCOS Compose overlay:

```sh
docker compose -f compose.yaml -f compose.scheduled.yaml -f compose.discos.yaml up -d --build
```

The ordinary scheduled deployment does not pass the token to the container. A configured DISCOS task without a token reports `not_configured`, makes no request and does not halt other tasks. Do not print `.env`, expanded Compose configuration or container environments when collecting diagnostics.

[The schedule file](../../deploy/schedules.json) sets the DISCOS interval to **168 hours**. This is a conservative application policy for slowly changing metadata, not an ESA quota. The normal minimum between collection attempts is 24 hours, including manual pulls and backfills. DISCOS has a separate scheduler loop so a long collection does not delay other feeds.

[The request configuration](../../deploy/discos.json) sets:

| Setting | Default | Behavior |
| --- | --- | --- |
| `request_interval` | `2s` | Minimum spacing between requests; configurable from 1 second to 1 hour. |
| `max_wait` | `60s` | Maximum wait for a request budget within a collection; configurable from 1 second to 10 minutes. |
| `max_pages` | `2000` | Collection bound; failure before the last page never publishes a partial replacement. |

The supplied v2 specification documents a maximum page size of **100**, but no fixed numerical request quota. Apsis requests 100 records per page, sorts by ID, and reads JSON:API pagination links and metadata. It follows only sequential pages on the same origin and objects path, preserving page size and sort. Redirects are not followed. Unexpected links, changed page counts, duplicate IDs, malformed records and oversized collections fail closed. Pagination is not an atomic upstream snapshot: records may change while pages are fetched.

The server's `X-RateLimit-Remaining`, `X-RateLimit-Reset` (Unix seconds), and `Retry-After` extend the request budget stored in PostgreSQL. If a zero/exhausted budget lacks a usable reset or retry time, Apsis conservatively waits an hour. The persisted budget, provider locks and collection floor apply across restarts and overlapping replicas. A wait exceeding `max_wait` stops the collection; an HTTP or validation failure pauses the source under the existing ingestion policy. There is no rapid retry loop. Resume does not erase the request budget or bypass safety floors.

Every page uses the documented JSON:API sparse fieldset `fields[object]=cosparId,satno,mass,width,height,depth,diameter,span`. Object resource IDs/types remain available under JSON:API. Apsis does not request names, shapes, relationships or other unused properties. The first live full-record collection exceeded the 90 MiB raw collection bound; selecting only the fields required for identity checks and physical bands reduces response size without raising that limit. Page size, sort and fieldset are preserved when a next link omits them; links cannot broaden the fieldset. Individual pages remain capped at 4 MiB, and composed/base64 archives at the existing 128 MiB snapshot limit. Size failures report `response_too_large`.

```sh
docker compose exec app apsis pull-status --provider discos-objects
docker compose exec app apsis schedule-status
docker compose exec app apsis schedule-resume --provider discos-objects
```

An explicit `apsis pull --provider discos-objects` uses the same controls. A full collection can take many minutes. Until it commits, readers retain the previous complete snapshot. Completed identical archives are deduplicated. Failed or interrupted pagination is discarded, not published as a complete snapshot; response-body diagnostics are suppressed for these authenticated requests.

## Private retention and offline seeding

Completed collections are archived under `data/raw/discos-objects/` using the existing raw retention policy. The private JSON wrapper has format `apsis-private-discos-pages-v1` and a `pages` array of base64-encoded exact HTTP response bytes. It is a multi-response archive, not a single upstream response. Manifests carry ESA attribution and `distribution: private-source-material-no-redistribution`. Archive directories use mode 0700 and payloads 0600. The runtime application UID owns newly created captures; filesystem operators may need privileged access for backup. Keep these captures and database backups private, including when moving them between environments.

`discos_records` stores private parsed identifiers and selected exact properties, linked to immutable import provenance. It is separate from public enrichment and analysis tables. This is enforced by application projections and tests; it does not add PostgreSQL RLS or prevent a database operator from reading records. Database audit history remains retained, while raw files follow the existing retention policy.

Offline import requires a complete private archive:

```sh
docker compose exec app apsis import --kind discos --file /data/discos-private.json --source esa-discos-objects-v2
docker compose exec app apsis seed --provider discos-objects --snapshot-dir /snapshots
```

Neither command contacts ESA. A standalone API page is not accepted as a full collection. CI uses hand-authored synthetic records from [the fixture](../../internal/catalog/testdata/discos-page.json), never account-owned responses, tokens or production snapshots.

## Derived API and object details

`GET /api/objects/{norad_id}/discos` reads retained data and returns an explicit `apsis-discos-derived-v1` projection containing only coarse profiles, a conflict count, attribution, timestamps and archive hashes. It has no raw or download mode; query flags cannot widen the projection. Empty coverage returns an empty profile list.

The latest retained snapshot per source supplies profiles by exact NORAD identifier. If both a catalog and DISCOS international designator are present and disagree, the association is withheld and counted as a conflict. Names are never used for matching. When the catalog designator is absent, only the exact source NORAD ID is available as identity evidence. Multiple source candidates remain separate. Missing records in a newer snapshot remove current coverage without deleting history or establishing object retirement.

| Derived field | Bands |
| --- | --- |
| Mass | Under 1, 1–<10, 10–<100, 100–<1,000, 1,000–<10,000, or at least 10,000 kg |
| Largest reported dimension | Under 0.1, 0.1–<1, 1–<10, or at least 10 m |

Unknown, null or zero mass/dimensions yield `Unknown`; Apsis does not infer missing measurements. Size uses the maximum available width, height, depth, diameter and span, and can underestimate an object's extent when coverage is incomplete. These are Apsis classification bands, not ESA risk categories or accuracy estimates. Enrichment stays current during historical orbital playback.

The inspector has a collapsed physical-context section with a short ESA source credit. Full attribution and methodology appear under **Source & attribution**; association warnings remain visible. The full notice always accompanies the API data, even when collapsed visually.

## Terms and attribution

Access is governed by [ESA DISCOS](https://discosweb.esoc.esa.int/) and the registered user's applicable terms. The supplied general terms specify peaceful use, private accounts with no account sharing, logged queries and data provided as is. Source-specific or complementary terms may also apply. Apsis additionally applies the account owner's stated prohibition on raw redistribution. Neither normalization nor an application account grants permission to share source records.

Derived outputs and the public Sources page carry ESA's supplied template:

> For providing our services we are using information from ESA DISCOS (Database and Information System Characterising Objects in Space), a single-source reference for launch information, object registration details, launch vehicle descriptions, as well as spacecraft information for all trackable, unclassified objects. We acknowledge ESA's efforts to maintain and operate this database with its APIs.

The UI/API also identify Apsis's derivation and note the lack of warranties or implied ESA endorsement. This integration does not declare DISCOS an open dataset or apply SatNOGS's CC BY-SA license to it. Any future calculation using DISCOS must propagate its attribution and respect the private-source boundary before adding fields to captures or exports.
