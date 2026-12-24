#!/usr/bin/env bash
# Scan the exported runtime image without giving the scanner a Docker socket.
set -euo pipefail
scanner=aquasec/trivy:0.77.0@sha256:6c905f47039ccead7e05e9c452b9a880e02d5a410d7eb6b70fa71fd9f7f54a36
mkdir -p test-results
docker save -o test-results/image.tar "${APSIS_TEST_IMAGE:-apsis:ci}"
scan() {
  docker run --rm -v "$PWD/test-results/image.tar:/image.tar:ro" "$scanner" \
    image --no-progress --input /image.tar "$@"
}
scan --format spdx-json > test-results/image.spdx.json
scan --scanners vuln --severity HIGH,CRITICAL --ignore-unfixed --exit-code 1
