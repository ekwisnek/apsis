# Frozen investigation-run comparisons

Signed-in users choose **Compare runs** in the investigation editor, or open
**Compare captured runs** below the library/editor. Select an investigation and
run for A and B, then compare. Both runs must already be in open documents;
open another saved investigation from the library to compare across investigations.
No saved-work content is fetched by the comparison itself. Open drafts and
imported, validated investigation documents can also participate.

The view is temporary session state, not a new persisted analysis or investigation
format. Captured runs, revisions, lineage, notes and current ad-hoc Analysis remain
unchanged. Swapping A/B clears the prior view and reverses the direction on the
next comparison. **Open A/B in Analysis** explicitly reopens frozen evidence in
its original tool; it does not rerun against current data. Changing a selection,
replacing a selected saved copy, cancellation, or account/session changes clears
the prior output and terminates active work. Merely switching workspace tabs
preserves the pair and completed view. Reload discards comparison selections.

## What is compared

- **Inputs:** exact captured field values, including settings, dates, queries,
  materialized IDs and selected element references. Arrays are compared in full;
  long values are shortened only in previews.
- **Evidence inventories:** element sets, source snapshots/provenance, captured
  catalog context, enrichment facts/association state and provider-file contents.
  Identity uses object/source/element references. Matching identity with different
  captured content or metadata is Changed; entries present in only one capture
  are Only A or Only B. These labels describe captures, not real-world additions,
  deletions, decay or loss of tracking.
- **Metrics:** recorded totals, failures and tool-specific summary values. History
  captures have no stored scalar output, so the selected mean orbital metric is
  derived from frozen OMM using the existing documented WGS-72 formula. No SGP4
  propagation, new orbital fitting or provider request occurs.
- **Result rows:** complete captured rows, including hidden action metadata and
  pass ground tracks, compared as exact multisets. Identical duplicate rows
  retain their multiplicity. Changing a value makes an old row Only A and its
  new version Only B; no encounter/pass matching or automatic event association
  is inferred. Different tools do not have their result tables aligned.

Evidence comparisons ignore instance-local element/observation/solution IDs and
source row numbers. Element identity is NORAD plus its supplied content reference;
original OMM values are independently fingerprinted. Provider row contents are
also compared independently of their supplied file hashes. Thus a copied claimed
hash cannot by itself conceal changed captured content. Exact duplicate evidence
references are counted once. These comparison fingerprints use canonical JSON
and SHA-256 (provider arrays use a sequence of per-row digests); they are internal
comparison identifiers, not replacements for original raw-file hashes, signatures
or proof of authenticity. Original source hashes remain separately visible.

## Numeric deltas and limits

B − A is shown only for finite numeric values with matching metric names/units
and compatible context. Deltas are withheld if tools, supported engines, primary
objects, materialized object sets, applicable absolute time windows, observing
places/regional geometry, grouping methods, supplemental source/maneuver variant,
or result schemas differ. Instance identifier numbers, missing values, nulls,
strings and booleans never receive numeric deltas. An unknown archived engine can
still be reviewed but cannot produce deltas; history scalars requiring that engine
are shown as unavailable.

Not every input difference prevents a delta. For example, two pass searches with
the same objects, place and UTC window can compare counts under different minimum
elevation settings. The view calls out changed inputs; deltas are descriptive and
do not establish cause, improved accuracy, maneuver confirmation or safety.

Result-row comparison uses exact recorded values, not rounded display values or
reproduction tolerances. A reproduced pass may therefore be numerically equivalent
under its established tolerances while still having exact row differences.
Truncated capture totals remain distinct from the rows actually stored. Secondary
tables without recorded full totals show unknown omitted counts, never assumed
zero. Source coverage and unseen rows cannot be inferred from a comparison.

Each section reports full captured counts and previews at most 50 differences
and optionally 50 unchanged entries. Rows and long fields are shortened only for
display; complete captured values participate in the comparison. Each result table
is separate. No cross-run chart resampling, statistical significance, collision
probability estimation, report export, sharing or new data ingest is added.

## Execution and privacy

Comparison runs in a dedicated Vite-bundled Web Worker embedded with other browser
assets in Go. Large captures can be canceled without a long main-thread comparison.
Only selected snapshots are copied to the worker; the result model contains bounded
previews and aggregates. No database/schema/API change is needed. Existing owner
checks govern loading saved documents; comparison cannot query another owner's work.
The entry point is private to signed-in users. Session-generation guards reject
late worker messages after cancellation, selection changes or logout. No comparison
state is written to localStorage, a server endpoint, or provider URLs.

## Checks

`web/scripts/comparison-calculations.cjs` covers identical/key-reordered evidence,
content changes behind reused hashes, portable identities, compatible/incompatible
metrics and contexts, missing values, unknown totals, duplicate rows, ground-track
changes, bounded previews and preserving originals. The script runs with the
existing `npm test` suites. Playwright covers real saved captures, same/cross-
investigation comparisons, reversed deltas, opening frozen runs, unchanged server
revisions, no source reads/writes during comparison, cancellation, delayed worker
messages at logout, themes and narrow layouts.
