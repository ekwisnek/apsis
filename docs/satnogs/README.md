# SatNOGS catalog enrichment

Apsis imports public **SatNOGS DB satellite and transmitter metadata** and displays it in the selected object's collapsed **SatNOGS · satellite & radio details** section. This pass includes names and aliases, source-reported satellite status/operator/countries/dates, radio frequency ranges in Hz, modes, baud rate, service, transmitter status, unconfirmed flags and original citations.

Listed statuses are community catalog reports, not live telemetry, recent reception evidence or proof that a radio is currently operating. The integration does not fetch observations, frames, telemetry, TLEs, imagery, ground stations or per-object upstream queries. Browser requests read Apsis's database only. Mission/source links are explicit external navigation; source text and URLs are escaped, and only HTTP(S) links are rendered as links.

## Licensing and attribution

[SatNOGS DB's data notice](https://db.satnogs.org/about/) and [API documentation](https://docs.satnogs.org/projects/satnogs-db/en/stable/api.html) distribute database/API data under **Creative Commons Attribution-ShareAlike 4.0 International (CC BY-SA 4.0)**. This is distinct from the upstream server software's license.

The SatNOGS-specific adapted dataset, Apsis's adaptations of those records, and Apsis-held database rights in that SatNOGS dataset are offered under CC BY-SA 4.0. Original records, citations and any source-supplied notices remain retained. The license notice identifies:

- **Title:** SatNOGS DB.
- **Credit:** SatNOGS contributors / Libre Space Foundation.
- **Source:** <https://db.satnogs.org/>; each source observation also retains its exact fetched URL when available.
- **License:** <https://creativecommons.org/licenses/by-sa/4.0/>.
- **Changes:** Apsis selects fields, normalizes numbers/timestamps, and associates records by exact identifiers; original source fields/citations remain in each record.
- **Notice:** material is provided as-is without warranties; no source endorsement is implied.

Attribution is attached to normalized records and API/download envelopes, visible alongside the object details, and included on the public Sources page. Raw archive manifests carry attribution and identify unchanged source bytes. The endpoint sends a `Link` header with `rel="license"`; its JSON download includes per-record attribution and provenance so those notices travel with a copied record. Retain these notices, original citations and change statements when redistributing; distribute adaptations of the SatNOGS material under the same license, without additional legal or effective technological restrictions.

The [legal code, sections 3 and 4](https://creativecommons.org/licenses/by-sa/4.0/legalcode.en) covers attribution, adaptations and sui generis database rights. Source labeling or separate tables alone does not determine the licensing of a future fused database. This implementation keeps the SatNOGS dataset and its exports explicit; it does not silently apply its license to other providers' individual contents or to Apsis application code. A future combined dataset/export must address those database-rights and license-compatibility questions before distribution.

## Deployment and offline import

Two cached bulk endpoints supply complete JSON arrays:

| Provider / import kind | Endpoint | Default interval / safety floor |
| --- | --- | --- |
| `satnogs-satellites` | `https://db.satnogs.org/api/satellites/` | 24 hours / 24 hours |
| `satnogs-transmitters` | `https://db.satnogs.org/api/transmitters/` | 24 hours / 24 hours |

The upstream implementation caches unfiltered bulk lists; Apsis avoids query parameters and per-object downloads. There is no metadata polling quota published in the referenced documentation: daily is a conservative Apsis policy. Telemetry-specific throttles are not presented as metadata API limits. Actual intervals are consumed from [deploy/schedules.json](../../deploy/schedules.json); the default development deployment remains offline.

```sh
docker compose exec app apsis pull --provider satnogs-satellites
docker compose exec app apsis pull --provider satnogs-transmitters
```

Manual and scheduled pulls share database locks and persisted request floors, including explicit missing-archive backfills. SatNOGS feeds share a family lock and stop after an HTTP/validation failure pending investigation and explicit resume. Existing conditional HTTP, Retry-After, no-redirect policy and raw retention apply. These pauses are independent of CelesTrak and other providers.

Imports and seeds do not contact SatNOGS:

```sh
docker compose exec app apsis import --kind satnogs-satellites \
  --file /data/satnogs-satellites.json --source satnogs-db-satellites
docker compose exec app apsis import --kind satnogs-transmitters \
  --file /data/satnogs-transmitters.json --source satnogs-db-transmitters
```

A complete JSON array of up to 100,000 records is accepted. Empty arrays are valid; paginated envelopes, duplicate identifiers, malformed IDs, invalid numeric values and reversed frequency ranges reject the snapshot atomically. Unexpected pagination is not followed or silently imported as a complete catalog. Raw responses remain in ignored `data/raw/satnogs-*`, with source/license manifests; [offline seeding](../snapshots/README.md) replays them. No API key, account or SatNOGS write capability is used.

## Identity and storage

Normalized SatNOGS records live in `satnogs_records`, linked to immutable `enrichment_imports` provenance. They do not enter the generic `analysis_rows`, GP elements, merged filter facets or SATCAT/GCAT facts. Source fields and original JSON remain preserved alongside normalized values, attribution, source review time, import/snapshot times and SHA-256 hashes. Earlier snapshots remain retained.

Object lookup uses exact `norad_cat_id`. Missing or zero NORAD IDs remain unassociated. **`norad_follow_id` is never an identity key**: a spacecraft can borrow another object's orbit for propagation. Names, aliases and approximate orbital similarity never establish an association. When a transmitter's SatNOGS satellite identifier conflicts with available satellite records for the requested NORAD ID, it is labeled unconfirmed and kept out of the primary radio cards. Conflicts remain inspectable and downloadable, with the original evidence. Multiple SatNOGS satellite identifiers claiming the same catalog ID remain distinct and are disclosed.

The newest complete snapshot per kind/source supplies current metadata, ordered by snapshot observation time and then import time, so a withdrawn transmitter does not remain in the current view indefinitely. Missing records do not establish spacecraft or transmitter loss. Snapshot time and source review time are shown separately. Existing analysis captures do not automatically acquire this new dataset; the licensed download is a separate source-specific export.

## Public API and downloads

```text
GET /api/objects/{norad_id}/satnogs
GET /api/objects/{norad_id}/satnogs?download=1
```

Both endpoints read only retained data and are available anonymously. They return `apsis-satnogs-object` version 1, the requested NORAD ID, attribution, satellite/transmitter records, identity conflicts, notices and a truncation flag. Downloads add an attachment filename; the payload and license are the same. At most 1,000 source records are returned for one object; truncation is disclosed and applies equally to viewing and downloading. An empty match is not evidence that an object lacks a radio. The original records include preserved citations; normalized frequencies are Hz, with no Doppler correction or link-budget calculation.

## Verification and references

Synthetic fixtures are under `internal/catalog/testdata/satnogs-*.json`. Tests cover source licensing in normalized records/archives/downloads, exact identities and follow-ID exclusion, conflicting satellite IDs, full-snapshot withdrawal/history, GP isolation, numeric/schema rejection, request floors and shared failure pauses. Chromium exercises the object inspector, attribution links, portable download and selection changes during a delayed request, with external browser requests blocked.

Provider implementation references: [API serializers](https://gitlab.com/librespacefoundation/satnogs/satnogs-db/-/blob/master/db/api/serializers.py), [cached bulk views](https://gitlab.com/librespacefoundation/satnogs/satnogs-db/-/blob/master/db/api/views.py), [models and identifier/frequency rules](https://gitlab.com/librespacefoundation/satnogs/satnogs-db/-/blob/master/db/base/models.py).
