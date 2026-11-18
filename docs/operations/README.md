# Ingestion diagnostics

Inspect persisted state without contacting upstream providers:

```sh
docker compose exec app apsis schedule-status
docker compose exec app apsis pull-status
docker compose exec app apsis pull-status --provider supgp-intelsat
docker compose logs --since 24h app
```

`pull-status` returns the latest 30 attempted pulls, optionally filtered by provider. Each new run includes its provider family, HTTP status, duration, outcome, reason, blocking provider and pause state. Older rows have empty diagnostic fields and an unknown (`null`) pause state. A deferred pull does not create a pull-history row because no request was attempted; scheduled deferrals appear in schedule state and logs.

`schedule-status` includes `last_outcome`, `last_reason` and `blocked_by`, alongside the existing failure count, pause flag and next run time. A family pause means another feed in the family blocks this feed; inspect the named provider's pull history. The pause flag on a pull describes that decision at the time, rather than the current schedule state.

## Logs and reason codes

Ingestion emits JSON records to stderr. Other application components may still emit plain text. `ingestion.pull` records manual and scheduled results, including attempts, deferrals and failures. `ingestion.schedule` records the persisted scheduling decision and next run. `ingestion.resume` records an operator resume request and whether a schedule row was updated. Separate `*_record_failed` events identify failures to persist operational state. Commands executed with `docker compose exec` write their logs to that command's terminal; scheduled pulls write to the application container logs.

Common reasons:

| Reason | Meaning |
| --- | --- |
| `family_paused`, `provider_paused` | Explicit resume is required after investigation. `blocked_by` identifies the paused feed. |
| `family_busy`, `provider_busy` | A database lock prevents concurrent ingestion. |
| `request_floor`, `retry_after` | A request is not eligible yet; inspect `next_eligible`. |
| `http_error`, `transport_error` | The provider rejected the request, or no usable response arrived. |
| `response_error`, `response_too_large` | The response could not be read or exceeded the existing size limit. |
| `validation_error`, `archive_error`, `persistence_error` | Parsing, raw archival or database persistence failed. |
| `imported`, `identical_snapshot`, `not_modified` | Successful import, duplicate payload or conditional HTTP revalidation. |
| `snapshot_available` | A backfill already has an archived capture. |
| `operator_resume` | An operator cleared a schedule pause. |

No retry policy changes accompany diagnostics. HTTP/validation failures still pause ingestion under the existing provider policy; transport failures retain scheduled backoff. Provider-family locks, request floors and `Retry-After` remain enforced across restarts and replicas. A resume does not bypass them:

```sh
docker compose exec app apsis schedule-resume --provider supgp-intelsat
```

## Error-response capture and privacy

For HTTP errors, `pull-status` includes a `diagnostics` object stored in PostgreSQL. Selected response headers include content metadata, cache validators, retry/rate-limit hints and request identifiers. Cookie and authorization headers are excluded. Text, JSON and XML error bodies can have a preview capped at 4 KiB, with at most 4 KiB plus one byte read and a two-second preview read deadline. Truncated or interrupted captures are marked accordingly. Binary/unknown content types and credential-bearing requests omit the preview and record why. Successful response bodies are not copied into diagnostics; validation failures retain selected headers while their payload remains in the existing raw archive.

URL user information, fragments and unrecognized query values are removed or redacted. Recognizable credential fields in text are redacted; this is best-effort sanitization, not a guarantee against secrets embedded arbitrarily in a public response. Body capture is suppressed when request credentials, cookies, a cookie jar or unrecognized URL parameters are detected. Body previews are never included in structured container logs. Pull diagnostics are available through the operator CLI, with no new public HTTP endpoint.

These bounded previews belong to pull audit history in PostgreSQL, not `data/raw/`; raw-file pruning does not delete them. Existing audit retention is unchanged. Historical failures cannot acquire a body retroactively: inspect their existing status and logs, then investigate before resuming an eligible request. Diagnostics never trigger an additional upstream request.
