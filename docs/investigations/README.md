# Investigation format v1

An investigation is a named, portable collection of analysis runs. Signed-in users can [save investigations privately to their account](../saved-investigations/README.md), or export JSON for portable storage. Anonymous investigations remain in the current tab until exported. Importing adds an investigation rather than overwriting an existing one. Identity collisions create a new investigation ID; run IDs and lineage are retained.

## Workflow

1. Open **Analysis** and complete a calculation.
2. Signed-in users choose **Add to investigation**, select a new or existing
   destination, and choose **Add and save run**. The analysis remains visible.
3. Open the **Investigations** tab to browse saved work, edit notes, and review
   captured runs. **Open in Analysis**, **Reproduce run**, and **Rerun with latest**
   open the corresponding analysis tool; derived runs retain their original.
4. Save editor changes with **Save to account**, or use **Export JSON** and
   **Import JSON** for portable evidence. Imports add a local document rather
   than overwriting saved work. Anonymous users use the portable-investigation
   disclosure in Analysis for capture/import/export.

There are up to ten runs per investigation and a maximum formatted export/import size of 64 MiB. If a capture exceeds these limits, export the existing investigation and start another with a smaller object scope. Save to account uploads the captured document to private account storage; JSON import alone remains browser-side and never changes stored catalog records. Reloading the page discards unsaved tab documents. Saved account copies can be reopened from the Investigations workspace.

## Envelope

```json
{
  "format": "apsis-investigation",
  "version": 1,
  "id": "generated-identifier",
  "title": "ISS pass study",
  "notes": "Question, assumptions, and findings",
  "created_at": "2026-11-14T12:00:00Z",
  "updated_at": "2026-11-14T12:10:00Z",
  "runs": [
    {
      "id": "run-identifier",
      "mode": "captured",
      "snapshot": {
        "tool": "passes",
        "engine": "apsis-passes/1;satellite.js/6.0.1",
        "started_at": "2026-11-14T12:00:00Z",
        "completed_at": "2026-11-14T12:00:05Z",
        "inputs": {},
        "evidence": {},
        "output": {}
      }
    }
  ]
}
```

The empty `inputs`, `evidence`, and `output` above illustrate the envelope only, not a valid complete run. Tool-specific TypeScript contracts and runtime validation are in `web/src/investigation.ts`. `mode` is `captured`, `reproduced`, or `latest`; derived runs include `derived_from`, referencing an earlier run in the same file. Dates include time zones, object IDs are positive integers, and source/element references use 64-character lowercase hexadecimal SHA-256 values. Numeric values must be finite.

## Tool snapshots and reproduction

| Tool | Inputs | Frozen evidence | Reproduce | Latest rerun |
|---|---|---|---|---|
| History | Object ID, metric, UTC dates, selected element hash | Object context and retained OMM observations, including source filename/hash/import time and element hash | Reconstructs the chart and table from embedded observations | Fetches current catalog context and retained history for the same object; retains metric/date range and selects the latest available set in that range |
| Passes | Materialized object scope/query, observer coordinates and ellipsoid height, absolute start, duration, minimum elevation, stale-hours threshold | Every analyzed object's normalized OMM, element ID/hash, OMM source references, captured types/facets; earliest 200 passes and full totals | Recalculates with frozen elements in the worker and checks against captured results | Reads the current catalog and reevaluates the captured query or explicit object IDs; keeps the original absolute UTC window and other parameters |
| Changes | Window choice plus resolved absolute since/until | Captured digest, full counts, newest 200 entries, before/after values, and all participating snapshot references, including preceding baselines | Reconstructs the archived digest without a database query | Queries current source comparisons; day/week windows advance to now, while “since last view” starts from its captured lower bound, subject to the existing 31-day limit |

A pass query records text search, object type, freshness, metadata facets, orbit classes, and freshness thresholds. Reproduction uses the captured object list directly: it does not reevaluate that query against changing metadata. Captured facets/types document the materialized selection; their complete enrichment/review histories are not embedded. Exact OMM evidence is embedded for every selected object, including those that failed propagation.

History IDs are convenient instance identifiers; content hashes are the portable element references. Catalog responses now expose element IDs/hashes and original OMM source observations. History responses expose element hashes. Digests include source snapshot references even when no object changes are emitted or the entry list is truncated.

Pass reproduction requires the recorded engine version and compares counts, object identity, clipping, epoch, timing, elevation, and ground tracks. Comparison tolerances allow up to 50 ms timing, 0.00001° elevation, and 0.000001° ground-track differences for floating-point platform variation. A mismatch is reported instead of silently claiming a successful reproduction. Unsupported engines can still reopen captured views; a latest rerun uses the current engine.

**Show on globe** uses the captured OMM for the selected object and identifies captured mode in the inspector. Other objects and enrichment remain current. The existing restore action returns to current elements. If the object is absent from Explore's catalog, Apsis explains that limitation rather than substituting another object. Active Explore filters are retained.

## Import boundaries

Import validates the envelope, version, identifiers, dates, ranges, provenance-reference shape, run lineage, record/result counts, and tool inputs before replacing a view. Imported strings are rendered as text. Files are not authenticated or signed: source hashes are provenance references supplied by the file, not proof of who authored it. Apsis does not fetch source URLs or contact providers while importing or reproducing. Standard application assets/settings still come from the Apsis server.

The portable format is independent of account storage. Private saved records now attach authenticated ownership and revision protection to the same document model; sharing, alerts and provider requests are not part of that persistence feature.

## Checks

- `node scripts/investigation-validation.cjs` in `web/` after `npm ci` exercises round trips, validation, filter reevaluation, engine compatibility, and numeric tolerances.
- `web/scripts/investigation-smoke.cjs` with Playwright and `APSIS_URL` checks actual exports, frozen reproduction, latest reruns, invalid imports, empty-catalog portability, mobile layout, themes, and browser request origins. `APSIS_ARTIFACTS` optionally selects the export/screenshot directory.
- Existing Go integration checks verify that catalog references match persisted element hashes and digest evidence retains the preceding source snapshot. Use only a disposable `APSIS_TEST_DATABASE_URL`; integration tests truncate its tables.
