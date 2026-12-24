# Apsis container releases

A Git tag such as `v0.1.0-rc.1` publishes
`ghcr.io/ekwisnek/apsis:0.1.0-rc.1` for Linux AMD64. Examples here describe
the naming convention. Check the [release runs](https://github.com/ekwisnek/apsis/actions/workflows/release.yml)
for versions that have actually shipped. Publication does not deploy Apsis.

## Version policy

Use [Semantic Versioning](https://semver.org/) for the application. The public
interface includes documented HTTP endpoints, CLI commands, configuration
and supported investigation formats. The Git tag is authoritative. The
private web package has its own development metadata.

- While pre-1.0, increment the minor version for breaking changes and describe
  migrations explicitly. Use patches for compatible fixes.
- From 1.0 onward, increment major for incompatible changes, minor for
  backward-compatible features and patch for backward-compatible fixes.
- Use `-rc.1`, `-rc.2` and similar suffixes for prereleases. No leading zeros
  on numeric identifiers. Build metadata containing `+` is excluded because
  container tags cannot represent it verbatim.
- Publish only the exact version. Never reuse a tag or move `latest`, minor or
  major aliases. Pin deployments to the registry digest.

## Maintainer setup

Require **CI ready** on `main`. Separately, add a tag ruleset for `v*` that
restricts creation to release maintainers and prevents updates and deletions.
Protect workflow changes in review. A tag can select workflow code, so the
ancestry check alone cannot enforce who is allowed to publish.

The [release workflow](../../.github/workflows/release.yml) uses GitHub-hosted
runners and the job-scoped `GITHUB_TOKEN`. No personal access token, provider
credentials or cluster access are required. Ensure Actions can write the
package. If a package already exists, check its Actions access for this repo.
Review [GHCR package visibility](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility)
separately after first publication. Test anonymous pulls before relying on
public access.

## Cut a release

Review the diff since the last release, migration requirements, known issues
and test results. Include a summary in the annotated tag. For example, to
prepare the first candidate from a clean, reviewed main checkout:

```sh
git switch main
git pull --ff-only origin main
git tag -a v0.1.0-rc.1 -m "Apsis 0.1.0 release candidate 1"
git push origin refs/tags/v0.1.0-rc.1
```

The tag must point to a commit in `main` history. The full read-only CI suite
runs on that commit. It tests the non-root image, generates an SPDX inventory
of runtime packages and Go modules, and rejects fixable high or critical Trivy
findings. The frontend lockfile has a separate npm audit gate. Only the final
job can push. It loads the tested archive, checks the labels and requires
GHCR to return 404 for the tag before uploading.

The job summary includes the digest. Public repository runs attest provenance
and the SPDX SBOM using GitHub Actions OIDC. Private runs skip attestation.
If the push succeeded but attestation failed, treat that version as incomplete.
Investigate and cut a new version. An existing registry tag blocks a retry.
A preflight check cannot prevent concurrent writes by other registry users,
so restrict package write access.

## Verify and deploy

Copy the full `ghcr.io/ekwisnek/apsis@sha256:…` reference from the successful
run into `IMAGE`. For a public release with attestations, run:

```sh
gh attestation verify "oci://${IMAGE:?}" --repo ekwisnek/apsis
gh attestation verify "oci://$IMAGE" --repo ekwisnek/apsis \
  --predicate-type https://spdx.dev/Document
docker pull "$IMAGE"
```

Use that reference in the deployment. Keep the previous digest and a verified
database backup. Check migration compatibility before rolling back.
