# GP–SupGP comparison


Analysis → Evidence & investigation → **GP–SupGP comparison** compares two explicitly selected retained solutions at identical UTC instants using Satellite.js SGP4 in TEME. Public CelesTrak feeds include ISS (`ISS-E`), GPS almanac (`GPS-A`), Starlink (`SpaceX-E`), Planet (`Planet-E`), GLONASS (`GLONASS-RE`), CSS (`CSS-E`), Intelsat (`Intelsat-E`) and Telesat (`Telesat-E`). Downloads use CSV/OMM, as requested by CelesTrak’s usage policy updated November 16, 2026. JSON/OMM snapshots remain supported for offline import and replay. All feeds enforce a two-hour request floor. Deployment intervals in `deploy/schedules.json` are two hours for ISS, CSS and Starlink; six hours for Planet, Intelsat and Telesat; and 24 hours for GPS and GLONASS. These are conservative application defaults, not claims about each provider’s publication cadence. Only the feeds listed in deployment configuration are scheduled. No authenticated Space-Track access is used. Ordinary development and browser analysis never contact providers.

SupGP imports use `--kind supgp` and remain in the analysis snapshot store, separate from `objects`, `elements` and GP history. They cannot change Explore's default GP solution or add unmatched objects to the globe. Raw CSV or JSON responses are archived in ignored `data/raw/supgp-*`; normalized source metadata, source observations, same-epoch revisions and all prior snapshots remain retained. A source failure stops the shared CelesTrak family for human investigation; explicit resume and request floors still apply.

Choose an object, GP history entry, SupGP source/variant, UTC start, 1/6/24-hour window and 15/30/60/300-second sample interval. The selector returns the newest 200 distinct SupGP solutions per catalog ID and discloses truncation; all database history remains stored. Repeated identical solutions show their latest source observation. The default supplemental choice prefers nominal solutions in the newest import, nearest the requested start. Names never establish identity: catalog IDs must agree, and supplied international designators must be valid and compatible. Conflicts stop the calculation. Missing SupGP coverage is reported explicitly.

Metrics are start separation, arithmetic sample RMS, sampled maximum/time, and signed radial/along-track/cross-track components in the GP orbital basis, for SupGP minus GP. Failed samples are counted and excluded from metrics. The table shows up to 200 samples spanning the entire window and including the sampled maximum; every successful sample contributes to statistics. Source-provided fit RMS is shown literally, with no assumed units, and is not confused with the calculated trajectory-separation RMS. Neither quantity is covariance, collision probability or independently measured position error.

Optional explicit `VALID_FROM`, `VALID_TO` and `MANEUVER_TIME` metadata are honored when provided in imported OMM records. These are supported metadata keys, not a claim that the configured public feeds publish them. Out-of-validity windows require an explicit extrapolation choice; a declared maneuver cannot be crossed by one run, and a `[PM]` variant cannot be used before its declared transition. Missing boundaries remain Unknown; epoch offsets report forward/backward propagation and never establish validity. No fit span or maneuver date is invented from adjacent epochs or a name marker. SGP4-XP/unsupported frames and models are rejected.

Investigations embed the chosen GP record and selected SupGP solution with element hashes, the GP imported-snapshot hash and the supplemental raw-source hash. Original GP HTTP responses remain archived and linked through pull records. They reproduce without a catalog or provider requests. Editing comparison controls and running reads retained data again. Rerun with latest refreshes GP and the captured supplemental source/variant, selecting the nearest-epoch solution in its newest import; it does not silently switch to another source or maneuver variant. The normalized selected-evidence hash is distinct from the raw source snapshot hash carried by the solution.

Explicit production seed:

```sh
docker compose exec app apsis pull --provider supgp-iss
docker compose exec app apsis pull --provider supgp-gps
docker compose exec app apsis pull --provider supgp-starlink
docker compose exec app apsis pull --provider supgp-intelsat
```

Offline import:

```sh
docker compose exec app apsis import --kind supgp --file /data/supplemental.json --source celestrak-supgp-iss-e
```

References: [CelesTrak SupGP](https://celestrak.org/NORAD/elements/supplemental/), [documented queries](https://celestrak.org/NORAD/documentation/sup-gp-queries.php), [usage policy](https://celestrak.org/usage-policy.php). The comparison measures source disagreement; evaluating actual accuracy requires suitable independent reference data.
