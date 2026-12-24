#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ ! ${1:-} =~ ^[a-z0-9.-]+(:[0-9]+)?/[a-z0-9._/-]+@sha256:[a-f0-9]{64}$ ]]; then
  echo 'Supply the pushed Apsis image as registry/repository@sha256:<64 hex digits>' >&2
  exit 1
fi
kubectl kustomize . | sed "s|image: apsis.invalid/apsis:replace-me|image: $1|"
