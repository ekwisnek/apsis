# Contributing to Apsis

Start with the [local demo](README.md#try-it-locally) and the
[testing guide](docs/testing/README.md). For a substantial change, open an
issue first to discuss scope, data rights and compatibility. Report security
issues [privately](SECURITY.md).

1. Branch from current `main`. Keep each pull request focused on one change.
2. Add regression tests with synthetic fixtures. Keep upstream requests out of
   automated tests. Never commit credentials, private investigations or live
   provider archives.
3. Run the relevant [development checks](README.md#development). Database
   tests truncate tables. Use the dedicated disposable PostgreSQL instance.
4. Describe the behavior change, checks run and any migration or rollback
   steps. Include screenshots for visible changes and call out breaking
   changes for the [release notes](docs/releases/README.md).
5. Wait for **CI ready**. Maintainers create release tags after merge.

When adding a provider or asset, document its attribution and redistribution
conditions in [DATA-LICENSES.md](DATA-LICENSES.md). Submit only material you
have permission to contribute under the applicable terms.
