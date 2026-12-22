#!/usr/bin/env bash
# Renders every Helm-based example, so a chart update that breaks one fails CI. Needs helm and yq.
set -euo pipefail
cd "$(dirname "$0")/.."

for values in examples/external-dns-values*.yaml; do
  echo "== $values"
  helm template external-dns external-dns --repo https://kubernetes-sigs.github.io/external-dns/ \
    --version "${EXTERNAL_DNS_CHART_VERSION:?}" -f "$values" >/dev/null
done

example=examples/app-template-flux.yaml
echo "== $example"
url=$(yq 'select(.kind == "OCIRepository") | .spec.url' "$example")
tag=$(yq 'select(.kind == "OCIRepository") | .spec.ref.tag' "$example")
yq 'select(.kind == "HelmRelease") | .spec.values' "$example" |
  helm template external-dns-controld "$url" --version "$tag" -f - >/dev/null
