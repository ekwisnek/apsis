# Raw snapshot retention

Apsis limits managed filesystem archives independently of PostgreSQL history.
The deployment policy is [deploy/retention.json](../../deploy/retention.json), mounted
read-only at `/etc/apsis/retention.json` and selected by `APSIS_RETENTION_FILE`.
No cleanup HTTP endpoint is exposed. Cleanup never contacts upstream providers.

## Default deployment policy

| Setting | Value |
| --- | --- |
| Scheduled cleanup | Enabled, every `24h` |
| Accepted captures | `30` days |
| Rejected captures | `14` days |
| Pending warning | Older than `24` hours |
| Archive size warning | `10737418240` bytes (10 GiB) |

These are application retention choices, not upstream polling requirements.
Capture age is measured from `archived_at` in UTC, not file modification time,
orbital epoch, or upstream observation date. Captures expire when strictly older
than their configured window.

Protection takes precedence over age:

- The latest accepted capture for each provider remains available for seeding.
- Captures whose hashes match each provider/URL's latest successful imported,
  unchanged, or revalidated pull remain available for conditional HTTP requests.
- Pending captures remain protected; old pending captures produce warnings for
  operator investigation instead of being guessed to be abandoned.
- Explicitly pinned captures remain protected until their pins are removed.

`providers` supplies complete per-provider accepted/rejected day overrides.
`pins` contains archive-relative manifest paths or provider/SHA-256 pairs:

```json
{
  "enabled": true,
  "interval": "24h",
  "accepted_days": 30,
  "rejected_days": 14,
  "pending_warning_hours": 24,
  "warn_bytes": 10737418240,
  "providers": {
    "gcat": { "accepted_days": 90, "rejected_days": 14 }
  },
  "pins": [
    "omm-active/20261116T120000.000000000Z-<actual-sha256>.manifest.json"
  ]
}
```

Replace the illustrative pin with a real manifest name. A provider/SHA-256 pin
protects every live capture of those bytes for that provider. Missing, misspelled,
or already expired pins abort cleanup. Remove obsolete pins deliberately;
pinning an expired capture cannot restore deleted bytes. Keep selected offline
seed bundles pinned, or copy an independent bundle outside the managed archive.

`warn_bytes: 0` disables the size warning. The threshold is not a hard cap:
protected snapshots are never evicted to meet it. Unknown policy fields and
invalid intervals, windows or pins are rejected. Policy files are read at command
invocation or service startup; restart the app after editing deployment policy.
Omitting `APSIS_RETENTION_FILE` disables automatic retention in native development.
Setting `enabled: false` disables scheduling but still permits explicit commands.

## Preview, apply and status

```sh
docker compose exec app apsis snapshots-prune --dry-run
docker compose exec app apsis snapshots-prune --apply
docker compose exec app apsis snapshots-status
```

Without either flag, `snapshots-prune` defaults to dry-run. Supplying both is an
error. Native usage requires `DATABASE_URL` and explicit archive/policy paths:

```sh
apsis snapshots-prune --snapshot-dir data/raw \
  --retention-file deploy/retention.json --dry-run
```

The JSON report lists eligible and protected captures with reasons, total
archive bytes, managed payload bytes, protected payload bytes and actual
reclaimable bytes after deduplication. Apply also reports expired capture count,
removed payload count and bytes removed. Existing expired-but-not-yet-unlinked
payloads are included in reclaimable bytes so interrupted deletions can resume.
Size totals describe the archive before the run; manifest metadata is retained.

`snapshots-status` reports persisted schedule state and the last scheduled
report/error. Manual runs report directly to stdout and do not advance the daily
schedule. Scheduled results and warnings are also written to application logs.
An enabled schedule starts one configured interval after first configuration.
Restarting does not reset its deadline; changing the interval recalculates it
from the previous start, bounded by the current time. Missed intervals do not
produce a catch-up loop. The scheduler checks for due work once per minute.

PostgreSQL atomically claims each scheduled run across replicas. A shared
archive advisory lock covers pulls, seeding and revalidation; cleanup needs the
exclusive lock. If the archive is busy, cleanup exits without changing files.
A scheduled busy/failure result is recorded and retried at the next configured
interval; an operator may retry the manual command sooner. Replicas must use
the same PostgreSQL database, shared archive storage, container archive path
and policy, as in the single-app Compose deployment.

## What deletion means

Before any expiration, cleanup validates the archive and hashes each existing
managed payload once. Corrupt manifests, unexpected missing live payloads,
checksum mismatches, symlinks, invalid pins and filesystem errors stop cleanup.
Only payload files referenced by valid managed manifests are eligible. Manually
supplied files, files without manifests, temporary downloads and files elsewhere
in `data/` are not deleted. They contribute to archive size when inside the root.

For each eligible capture, its manifest is atomically rewritten with
`expired_at`, preserving provider, timestamps, SHA-256, size, HTTP validators,
validation outcome and pull-run association. Payload bytes are removed only
when no live capture references that file. Identical bodies are shared within
each provider directory, so expiring a capture need not free any payload bytes.
Manifests remain in place as compact expiration records; their growth is not
bounded by this payload retention policy.

Expiration metadata is written before unlinking payloads. If interrupted, the
next run can finish deleting the remaining unreferenced payloads. A partial
failure reports the completed counts; database source/history rows are untouched.
`seed` skips expired captures. `snapshot-revalidate` reports intentional
expiration distinctly from a missing or corrupt file. Neither operation fetches
a replacement. Old pull-run manifest references continue to resolve to metadata,
even when the raw payload has expired.

There is no database-row retention, backup pruning, archive compression, cloud
storage tiering, or deletion of orphan downloads in this policy. Original source
record payloads retained in PostgreSQL remain available to the existing read
APIs. Database retention requires a separate decision because it affects
analysis, historical reproduction and source access.

## Verification

Targeted tests cover policy parsing, deduplicated payload accounting, per-provider
windows, pins, pending warnings, checksums/symlinks, protected conditional baselines,
dry-run behavior, actual deletion, interruption recovery, offline seeding,
expiration errors, unchanged database history, `304` responses and persisted
schedule claims across concurrent runners. Integration tests use only
`APSIS_TEST_DATABASE_URL`, which must name a disposable database; provider
responses come from local HTTP fixtures. No external data provider is contacted.
