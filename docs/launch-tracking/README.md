# Launch tracking


Analysis → Catalog intelligence → **Launch tracking** shows upcoming and recent Earth-origin orbital launches using [The Space Devs’ Launch Library 2](https://ll.thespacedevs.com/docs/). The 2.3.0 normal-mode adapter imports the nearest 100 upcoming and latest 100 previous launches, excludes suborbital launches in the query, and never follows pagination. This is a bounded operational window, not a complete launch history. The provider’s total and pagination indicator remain in frozen source evidence. Known non-Earth launch origins are excluded; unknown origins remain unknown. Earth-origin missions can have non-Earth destinations, shown separately as mission context.

Published NET (“no earlier than”), date precision, windows, status, provider, vehicle, site, mission and target orbit remain source-reported. Do not interpret estimated dates as confirmed liftoff times. Search and date/view filters operate on retained snapshots. Changes compare NET, windows, precision and status against the most recent differing retained observation of the same LL2 UUID, with both file hashes and the earlier snapshot timestamp. Without a previous observation, schedule change is unknown. Absence from a later bounded page does not prove cancellation. Raw responses and normalized snapshot history remain retained.

Catalog links require an exact `YYYY-NNN` LL2 launch designator and the corresponding catalog `OBJECT_ID` prefix. Names, operators and dates never create identity matches. Missing associations can reflect cataloging delay or missing elements. The existing **Launch families** analysis remains available for exploring cataloged payloads, stages and debris. Launch tracking can capture, export and reproduce investigations without provider requests, including when no orbital catalog is loaded.

Deployment intervals live in `deploy/schedules.json`, defaulting to six hours per feed. The one-hour request floor per feed is Apsis policy, not a claimed LL2 requirement; the [documented anonymous limit](https://ll.thespacedevs.com/docs/) is 15 requests/hour. Manual, scheduled, replica and backfill calls share persisted floors; launch feeds share a database lock and pause after an HTTP/validation failure. `Retry-After` is honored. Other programs sharing your public IP also consume the provider quota. Requests are conditional when validators are available. Browsing never pulls providers, and default development remains offline.

Explicit production seed (raw captures are saved under ignored `data/raw/launches-*`):

```sh
docker compose exec app apsis pull --provider launches-upcoming
docker compose exec app apsis pull --provider launches-recent
```

Offline seed/testing accepts LL2 page JSON through the same importer:

```sh
docker compose exec app apsis import --kind ll2 --file /data/launches.json --source tsd-launches-upcoming
```

Synthetic offline fixture: `internal/catalog/testdata/launches.json`. Schema and API formats: [official LL2 OpenAPI schema](https://ll.thespacedevs.com/2.3.0/schema/). No API key or Space-Track credentials are involved.
