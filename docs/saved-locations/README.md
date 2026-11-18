# Saved places and regions

Signed-in users can maintain a private location library under **Investigations →
Saved places & regions**. It is independent of an individual investigation. Create
or edit a named observing place or Earth region, add optional notes, and explicitly
save changes. Search the library by name; deletion requires inline confirmation.
Editor drafts survive workspace navigation but are discarded on reload or sign-out.

**Place-based passes**, **Observation planner**, and **Regional access** contain
compact Saved places/regions disclosures. Save current coordinates under a new
name, or select an existing location and choose **Load selected**. Loading copies
its geometry and height into the analysis inputs and invalidates the current
result. It does not run a calculation, change the object/time scope, or establish
a live link to the saved record. Existing captured investigation runs retain their
own coordinates; later location edits/deletions do not rewrite their evidence.
Saving an edited tool location creates a new library entry; update an existing
entry explicitly in the library editor.

Places use latitude (-90–90°), longitude (-180–180°), and height above the
ellipsoid (0–9000 meters). Regions accept a single GeoJSON Polygon, a Feature with
that geometry, or a longitude/latitude ring in the browser; storage uses a closed
ring. Empty region fields show faded guidance for extracting a Polygon geometry
from a FeatureCollection and an example longitude/latitude ring. The guidance
disappears on focus and returns when the empty field loses focus; it never becomes
submitted geometry. The same guidance appears in Regional access. Regions allow 3–100 vertices, no holes or MultiPolygons, no self-intersections
or zero-area geometry, and at most 180° unwrapped longitude span. Dateline-crossing
rings are supported. Region height supplies the sampled site height; grid spacing,
elevation mask and search duration remain analysis settings. No PostGIS, geocoder,
map provider, or upstream request is added.

## Storage and access

`saved_locations` stores normalized geometry, name, notes, creation/save times and
an opaque revision token, keyed by authenticated owner and server-generated ID.
Every API requires an active signed-in account with its temporary password changed.
Administrators have no override to read another account's library. Other-owned and
missing IDs both return 404. Application ownership checks apply; this does not add
PostgreSQL row-level security or restricted-source permissions.

The library is limited to 100 entries per account, names to 200 characters and notes
to 10,000 characters; request bodies are limited to 32 KiB. Account-row locking
serializes quota/revision checks with concurrent writes and account deletion.
Disabling an account retains its locations; account deletion erases them in the
same transaction as profile/credential erasure. Database operators and retained
backups remain subject to the deployment's access/backup policies. Raw-source
cleanup does not affect saved locations.

| Method | Path | Result |
| --- | --- | --- |
| GET | `/api/locations` | Owner's library including geometry and revisions, sorted by name |
| GET | `/api/locations/{id}` | Owner's saved entry and revision ETag |
| POST | `/api/locations` | Create an entry with server-generated ID, returning 201 |
| PUT | `/api/locations/{id}` | Replace entry with matching revision |
| DELETE | `/api/locations/{id}` | Delete entry with matching revision |

Create/replace bodies contain `name`, `notes`, `kind` (`place` or `region`),
`elevation`, and either `latitude`/`longitude` or `polygon`. Owner IDs, record IDs,
revision tokens and timestamps cannot be supplied in document bodies. Responses
are no-store; mutations use existing same-origin and CSRF protection. PUT/DELETE
require `If-Match: "REVISION"`: missing is 428, malformed is 400, stale is 409.
Conflict handling preserves the editor draft; refresh the list and explicitly
choose Edit to load the newest record before applying changes. Browser identity
changes clear the private library/editor/options; late responses cannot restore
them. Coordinates already copied into an analysis are analysis inputs, not a
live private-library view.

## Verification

Go tests cover geometry bounds, ring closure, dateline cases, malformed and
self-intersecting regions, HTTP authentication/CSRF, temporary-password accounts,
owner isolation including administrators, stale updates/deletes, quotas and
account erasure. Playwright covers anonymous isolation, saving/reloading/editing,
reuse across tools, frozen evidence after location edits, revision conflicts,
confirmed deletion, both themes, narrow layouts and logout during delayed reads.
All tests use synthetic fixtures and disposable PostgreSQL with no provider pulls.
