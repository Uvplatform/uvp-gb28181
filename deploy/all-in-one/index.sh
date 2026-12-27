#!/usr/bin/env bash
# Combine two tested docker save archives without rebuilding or publishing intermediate tags.
set -Eeuo pipefail
if [ "$#" != 3 ]; then
  echo 'Usage: index.sh amd64.tar arm64.tar new-oci-directory' >&2
  exit 2
fi
command -v regctl >/dev/null
command -v jq >/dev/null
mkdir -m 700 "$3"
layout="ocidir://$3"
build=
for arch in amd64 arm64; do
  archive=$1
  if [ "$arch" = arm64 ]; then archive=$2; fi
  # Accept just the executable platform. BuildKit may add an unknown/unknown
  # provenance manifest which is not another OS/CPU combination.
  regctl image import "$layout:$arch" "$archive"
  regctl image inspect "$layout:$arch" --platform "linux/$arch" --format '{{json .}}' |
    jq -e --arg arch "$arch" '.os == "linux" and .architecture == $arch and
      .config.Entrypoint == ["/usr/bin/tini","--","/usr/local/bin/uvp-container"] and
      .config.Healthcheck.Test == ["CMD","/usr/local/bin/uvp-container","health"]' >/dev/null
  info=$(regctl image get-file "$layout:$arch" /opt/uvp/version.json --platform "linux/$arch")
  version=$(jq -er 'select(.name=="uvp-gb28181") | .version | select(test("^[0-9]+[.][0-9]+[.][0-9]+$"))' <<<"$info")
  identity=$(jq -er '[.version, (.build_id | select(length>0))] | select(length==2) | join("/")' <<<"$info")
  if [ -n "$build" ] && [ "$identity" != "$build" ]; then
    echo 'Inconsistent release or build ID' >&2
    exit 1
  fi
  build=$identity
done
regctl index create "$layout:$version" --ref "$layout:amd64" --ref "$layout:arm64" \
  --platform linux/amd64 --platform linux/arm64
regctl manifest get "$layout:$version" --format raw-body |
  jq -e '[.manifests[].platform | .os + "/" + .architecture] | sort == ["linux/amd64","linux/arm64"]' >/dev/null
regctl manifest get "$layout:$version"
