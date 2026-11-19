# HTTP API

This lists core endpoints. Feature-specific APIs are documented in the [task guides](../README.md); route implementations are in [server.go](../../internal/server/server.go). Browser data endpoints read retained Apsis data and do not proxy upstream providers.

## Core endpoints

- `GET /api/health`: database readiness.
- `GET /api/settings`: deployment freshness thresholds.
- `GET /api/catalog`: latest normalized OMM, confirmed type set, filter facets, and import timestamp.
- `GET /api/filter-labels`: readable country/ownership and owner/operator filter labels from local dictionaries.
- `GET /api/objects/{id}/history`: stable element IDs and all orbital-source observations.
- `GET /api/objects/{id}/enrichment`: source observations, resolved code definitions, decisions, and provenance.
- `POST /api/reviews`: administrator-only approve/reject decision, attributed to the signed-in user; requires a CSRF token.
- `GET /api/reviews/{observation_id}`: decision audit history.
- `GET /api/auth/me`: current account and CSRF token, or an anonymous session.
- `POST /api/auth/login`, `POST /api/auth/logout`, `POST /api/auth/password`: local session and password management.
- `GET /api/profile`, `PATCH /api/profile`: private personal details for the signed-in user.
- `GET /api/admin/users`, `GET /api/admin/users/{id}`, `POST /api/admin/users`, `PATCH /api/admin/users/{id}`, `DELETE /api/admin/users/{id}`: administrator-only account lifecycle management.

- `GET /api/ssa-data?kind=weather&from=YYYY-MM-DD&to=YYYY-MM-DD`: retained multi-source weather observations and NOAA bulletins over at most 366 inclusive UTC days. See [selection, provenance and limits](../earth-ssa/README.md).

- `GET /api/objects/{id}/satnogs` (or `?download=1`): public retained satellite/transmitter metadata with portable CC BY-SA 4.0 attribution. See [SatNOGS API and limits](../satnogs/README.md#public-api-and-downloads).

- `GET /api/objects/{id}/discos`: attributed Apsis-derived mass/size bands only; no original records, exact properties or download mode. See [DISCOS boundaries and methodology](../discos/README.md#derived-api-and-object-details).
