# Private watchlists and in-app alerts

Signed-in analysts use **Investigations → Watchlists & alerts** to maintain
watchlists, configure rules and review an inbox. The Investigations tab shows an
unread badge. Monitoring is server-side: closing the browser does not stop it.
There is no email, SMTP, browser push subscription, or upstream request per user.

## Rules and interpretation

A watchlist contains 1–200 distinct NORAD numbers and optional notes. Numbers
need not be in Explore: adding one never fetches an object. Each account can own
20 watchlists and 20 rules. The initial detections are:

- **Published close-approach reports:** latest retained public CelesTrak SOCRATES
  Plus reports, matching either object, within the chosen upcoming TCA horizon
  (1–168 hours) and miss-distance threshold (0.001–1000 km). The first qualifying
  encounter generates a notification; material distance, relative-speed or
  maximum-probability changes generate updates. Changes in names alone do not.
  Object order is canonicalized for encounter identity; source and exact TCA
  are part of that identity, so a changed TCA is a new encounter. The periodic
  evaluation also detects reports entering the horizon without another import.
  SOCRATES maximum-model probability is not operator-covariance Pc. Native or
  normalized CDMs and authenticated Space-Track data are deliberately excluded.
- **Low mean perigee:** descriptive WGS-72 mean perigee at or below a threshold,
  with an explicit maximum element age. Notify on first detection after the
  baseline, then suppress repeats until eligible elements rise above it.
- **Mean-element changes:** absolute perigee or inclination changes between
  consecutive eligible retained sets from the same GP source. At least two
  eligible sets are needed. This is a mean-element comparison, not common-time
  SGP4 position residuals, maneuver confirmation or collision-risk assessment.

Element conditions are independent per GP source; source disagreement is not
silently fused into one condition. Old epochs are ignored; newer same-epoch
revisions can update a condition. Missing, future, stale or non-positive-perigee
sets cannot clear/rearm a low-perigee condition. A gap in eligible evidence does
not establish recovery. Threshold and freshness defaults are application
heuristics, not accuracy guarantees or operational safety criteria.

A new, edited, or re-enabled rule first performs a **baseline-only** evaluation,
without historical notifications. The UI displays Baseline pending until it
succeeds. Watchlist edits also restart dependent baselines. Existing alerts
remain. Disabled rules and disabled/deleted accounts are not evaluated; account
re-enablement can process still-relevant retained imports since the last cursor.

The inbox shows event time separately from detection time, rule attribution,
affected objects, captured evidence and source references. **Mark read** clears
unread state; **Acknowledge** records that the analyst reviewed the alert and also
marks it read. Neither action resolves the condition or changes source facts.
Read/acknowledgment are monotonic and idempotent. The inbox returns 50 entries per
page with an Older action and an unread filter. Explore/current-analysis actions
use today's retained catalog, not a reproduction of alert evidence; an object
absent from Explore keeps its evidence but cannot use those actions.

## Deployment and jobs

Compose mounts `deploy/alerts.json` through `APSIS_ALERT_FILE`. Native development
without this environment variable starts no alert worker, while public analysis
still works. Alert evaluation reads only PostgreSQL. The default configuration:

| Setting | Value | Meaning |
| --- | --- | --- |
| `poll_interval` | `30s` | Backend scans for due work |
| `evaluation_interval` | `5m` | Periodic rule reevaluation when imports have not changed |
| `job_timeout` | `30s` | Bound one evaluation transaction |
| `retry_max` | `1h` | Maximum exponential retry delay |
| `browser_poll_seconds` | `30` | Visible-page authenticated unread/inbox refresh |
| `retention_days` | `90` | Alert inbox retention, independent of source/raw retention |
| `max_events_per_account` | `2000` | Keep newest inbox entries per account |
| `source_batch` | `10` | Maximum import notifications processed per evaluation |

These are application workload settings, not provider-rate policies: this worker
never contacts providers. Upstream schedules and rate floors are unchanged.
Deploy the same configuration on overlapping replicas. Restart after config
changes. Set `enabled:false` to stop automatic evaluation without deleting work; this
also pauses inbox cleanup until evaluation is enabled again.

Successful OMM and SOCRATES imports atomically append compact source notifications
through PostgreSQL triggers on import completion. Failed/duplicate imports create
no new work. The importers' existing advisory lock serializes notification commit
order, allowing durable cursors without skipping an earlier uncommitted import.
Import transactions do not lock user rule/job rows. Jobs with new relevant input
become due on the next worker poll; unrelated imports do not trigger them. The
periodic schedule handles time windows and health checks. A batch backlog remains
pending and continues on subsequent polls.

Workers claim the account then the due job using PostgreSQL row locks with
`SKIP LOCKED`. This matches account-management lock order; jobs also take a shared migration
advisory lock to avoid table-lock inversions during rollouts. Condition updates,
event insertion and cursor advancement commit together; retries/restarts cannot
partially consume an import. Notification keys and retained condition/report
fingerprints suppress repeated unchanged input. Serialization conflicts retry
without advancing a cursor. Other failures retain progress and schedule bounded
exponential retries. Timeouts roll back evidence/events and persist retry state
using a separate connection. Shutdown cancellation leaves work for restart.
Queries matching over 2000 report rows in one snapshot fail visibly, preserving
progress, rather than claiming complete evaluation of a truncated subset.

For an explicit operator-only evaluation using deployment configuration:

```sh
docker compose exec app apsis alerts-run-once
```

The command requires an enabled `APSIS_ALERT_FILE`; it does not start a scheduler
or fetch a provider. The browser has no endpoint to invoke evaluations or pulls. Visible-page status
polls count as session API activity; the existing absolute session lifetime remains
in force, and polling stops while the page is hidden.

## Health, retention and ownership

The UI shows worker enabled/disabled state, its last check, delays, rule baseline
state, last successful evaluation, pending imports, errors, latest retained import
and (for element rules) watched objects without eligible elements. The latest
import time is not an accuracy/coverage guarantee. Partial source coverage and
provider outages can leave stale retained data even when evaluations succeed.
An empty inbox never establishes safety or current complete monitoring.

Each event embeds compact source evidence: normalized report or before/after OMM,
source and element hashes, timestamps, thresholds and method. Later source
updates/raw-file pruning do not rewrite it. Inbox retention/caps remove oldest
entries; active condition/fingerprint state is separate, so inbox cleanup does
not rearm ongoing conditions. Past-TCA report state is pruned on evaluation.
Deleting a rule deletes its jobs, conditions and alerts. Deleting a watchlist also
deletes its rules and alerts; the UI requires explicit confirmation. Saved
investigation documents are unaffected. Account deletion erases all monitoring
records in the same transaction as other private account data.

All routes are private, no-store and owner-scoped, including administrator reads.
Mutations require existing same-origin/CSRF protections; editing/deleting lists or
rules additionally requires their revision ETag in `If-Match`. Missing is 428,
malformed is 400, stale is 409, and missing/other-owned IDs are both 404. Browser
identity/session changes clear private drafts, inbox data and timers; generation
guards reject delayed responses. Application ownership is enforced; no PostgreSQL
RLS, sharing, restricted-source entitlement or encryption is added.

| Method | Path | Purpose |
| --- | --- | --- |
| GET / POST | `/api/watchlists` | List/create owner's watchlists |
| PUT / DELETE | `/api/watchlists/{id}` | Revision-protected replace/delete |
| GET / POST | `/api/alert-rules` | List/create rules and evaluation status |
| PUT / DELETE | `/api/alert-rules/{id}` | Revision-protected replace/delete |
| GET | `/api/alerts/status` | Owner unread/unacknowledged counts and worker health |
| GET | `/api/alerts?unread=true&before=ID` | Owner inbox, newest first, 50 entries |
| PATCH | `/api/alerts/{id}` | `{"action":"read"}` or `{"action":"acknowledge"}` |

## Verification

Go tests use disposable PostgreSQL to cover baseline suppression, low-perigee
rearming, missing/invalid data, same-source changes, concurrent workers, retries,
retention, repeated/materially updated reports, probability semantics, CDM
exclusion, source-batch rollback, private APIs/revision conflicts, read versus
acknowledgment and account erasure. Browser tests create watchlists/rules, execute
the real worker against synthetic imported evidence, review/read/acknowledge,
reload, edit/disable, and clear private state at sign-out. The offline test server
removes alert/provider schedule configuration from inherited deployment settings;
explicit test worker commands use only the disposable test database.
