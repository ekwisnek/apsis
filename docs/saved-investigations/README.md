# Private saved investigations

Signed-in analysts and administrators can save an investigation to their account,
reopen it after a reload, update it, save a separate copy, or delete it. The saved
payload is the existing portable investigation v1 document: captured inputs,
source evidence, results, title, notes, run identifiers and lineage remain together.
Saving does not fetch providers, import source records or recalculate an analysis.

## Workflow

Signed-in users have an **Investigations** workspace tab beside Explore and
Analysis. It contains a searchable saved-work list, open drafts, title and notes,
captured-run history, and evidence details. Opening saved work stays in this tab;
choose **Open in Analysis** to inspect a captured result in its original tool.
Reproduce and rerun actions also open Analysis and append a derived run to the
investigation, preserving earlier runs and lineage.

From **Analysis**, choose **Add to investigation** after completing a calculation.
The result is frozen before the destination chooser opens. Select a new named
investigation, an open draft, or saved work, then choose **Add and save run**.
The analysis view and inputs stay in place. Existing runs remain unchanged; a
loaded unsaved draft is preserved and included when chosen. **Review in
Investigations** opens the saved-work workspace without discarding the ad-hoc
Analysis state. Canceling the chooser does not append or save a run.

Use **Save to account** for subsequent title/notes or run changes. The save-state
label distinguishes saved work from local edits. Anonymous users retain portable
investigation JSON capture/import/export in an Analysis disclosure, while the
private tab and saved-work APIs require sign-in. Direct anonymous navigation to
`#investigations` displays a sign-in guard without requesting saved work.

The library is ordered by server save time and supports local title search.
Opening a server copy preserves an existing unsaved draft as a separate local
document rather than overwriting it. **Save a copy** creates a distinct
investigation with a new document identity while retaining captured runs and
lineage. **Delete selected saved work** requires inline confirmation; an open
draft remains in the tab until the analyst leaves or signs out, allowing an
explicit re-save or export.

Edits remain local until Save or Add and save is clicked. Leaving/reloading can
discard unsaved changes. There is no background saving. An older tab cannot
silently overwrite a newer version: the server rejects stale revisions, and the
UI keeps the draft so the user can open the latest copy or save separately.
The tab follows theme settings, supports mobile layouts and keyboard tab
navigation, and preserves its editor state when users switch views. Session or
account changes clear private editor/library content and pending capture choices.

Signed-in users can also [compare frozen captured runs](../run-comparisons/README.md),
manage [reusable places and regions](../saved-locations/README.md), and configure
[watchlists and in-app alerts](../alerts/README.md) in Investigations.

## Access and lifecycle

All `/api/investigations` routes require an active signed-in account whose temporary
password has been changed. Both application roles can manage their own work.
Every SQL read/update/delete includes the authenticated owner ID; an administrator
has no API override to read another account's investigations. Missing and
other-owned identifiers return the same 404 response. There are no share links
or public investigation endpoints.

Ownership comes from the server session, never submitted JSON. Writes use the
existing same-origin and CSRF controls. Account switching, logout or a detected
expired session clears account-scoped saved/draft documents and library metadata
from the investigation editor. Disabling an account retains its work but revokes
access; deleting an account removes its saved documents in the same transaction
that erases profile/credential data. Shared source/orbital history is unaffected.
Deployment operators with PostgreSQL or backup access can access stored content;
this feature supplies application-level ownership checks, not encryption or
PostgreSQL row-level security. Historical backups follow deployment backup policy.

## API

| Method | Path | Behavior |
| --- | --- | --- |
| GET | `/api/investigations` | Owner's metadata list, newest save first; no embedded evidence |
| POST | `/api/investigations` | Create a private document; JSON request body is the v1 document; returns metadata with 201 |
| GET | `/api/investigations/{id}` | Owner's metadata plus `document`, and revision ETag |
| PUT | `/api/investigations/{id}` | Replace the owner's saved document with matching ID and revision |
| DELETE | `/api/investigations/{id}` | Delete the owner's saved document with matching revision |

Create/update responses include an opaque `revision` token and matching ETag.
PUT/DELETE require `If-Match: "REVISION"`: missing preconditions return 428,
malformed/wildcard preconditions 400, and stale revisions 409. A create for an
already-owned ID returns 409. Different accounts may independently save the same
portable document ID. Revision tokens are newly randomized on every write,
including deletion followed by recreation, so old tabs cannot update a new record
using a reused sequence number. Responses are `no-store`.

The server validates document version, envelope, identifiers, timestamp ordering,
text/run/size limits, tool names, snapshot structure and run lineage. It rejects
ambiguous duplicate JSON keys, prototype-related keys, invalid UTF-8, excessive
nesting and non-finite numerical values. The browser additionally validates all
tool-specific evidence/numerical contracts before saving and reopening. Stored
JSON is inert user-supplied evidence; persistence does not certify its truth or
verify source authenticity. No submitted URL is fetched.

## Storage limits

Each saved document is limited to 64 MiB and ten runs. Deployment settings:

| Environment variable | Default | Allowed |
| --- | --- | --- |
| `APSIS_INVESTIGATION_MAX_COUNT` | 100 per account | 1–1000 |
| `APSIS_INVESTIGATION_MAX_BYTES` | 268435456 (256 MiB per account) | 1–8589934592 bytes |

Compose passes these settings from deployment environment or `.env`. Restart the
application after changing them. A lower quota preserves existing records and
allows deletion; a save must fit within the new limits. Per-account row locking
makes quota checks and revision checks atomic across requests/replicas, and
coordinates writes with account deletion. Document bodies are stored as PostgreSQL
`json`, preserving submitted evidence bytes and avoiding jsonb numeric expansion;
metadata is stored separately for efficient listing. Quota byte counts use the
stored request size and exclude PostgreSQL indexes/TOAST overhead.

Oversized documents/quota failures return 413. One upload is processed at a time
per application instance to bound parsing memory; competing uploads receive 429
with Retry-After. Upload reads have a two-minute deadline. This is independent of
raw-source retention: saved documents keep their embedded evidence when raw files
expire and until their owner or account lifecycle deletes them.

## Verification

- `internal/investigations/store_test.go`: malformed envelopes, identifiers,
  bounds, lineage, unsafe/ambiguous JSON, ownership (including administrator
  isolation), exact evidence round trips, concurrent edits, quotas, stale deletion,
  revision reuse prevention and account deletion cleanup.
- `internal/server/investigations_test.go`: anonymous/other-account denial,
  CSRF, password-change requirements, HTTP status/content/ETag contracts and
  create/read/update/delete behavior.
- `web/tests/saved-investigations.spec.ts`: real database save/reload/open,
  tab visibility/keyboard access, frozen ad-hoc captures into new/existing work,
  preserved analysis state and earlier runs, conflicts, copies, deletion, mobile
  widths and clearing private editor state/pending captures at logout.

All run through the existing hosted CI ready gate with synthetic fixtures and
disposable PostgreSQL. See [testing](../testing/README.md) for local commands.
