#!/bin/sh
# Mandatory macOS codec gate. The camera sample is CC0, raw.pixls.us #2414.
set -eu
cd "$(dirname "$0")/.."
[ "$(uname -s)" = Darwin ] || { echo 'This gate requires macOS.' >&2; exit 1; }
command -v vips >/dev/null || { echo 'Install the external decoder: brew install vips' >&2; exit 1; }
fixture_dir=$(mktemp -d "${TMPDIR:-/tmp}/rizek-image-fixture.XXXXXX")
trap 'rm -f "$fixture_dir/sony-a7iii.arw"; rmdir "$fixture_dir"' EXIT HUP INT TERM
if [ -n "${RIZEK_IMAGE_ARW_FIXTURE:-}" ]; then
  camera_fixture=$RIZEK_IMAGE_ARW_FIXTURE
else
  camera_fixture="$fixture_dir/sony-a7iii.arw"
  curl --fail --location --max-time 180 --output "$camera_fixture" 'https://raw.pixls.us/getfile.php/2414/nice/Sony%20-%20ILCE-7M3%20-%2014bit%2014bit%20compressed%20%283%3A2%29.ARW'
fi
RIZEK_IMAGE_ARW_FIXTURE="$camera_fixture" go test -tags rizek_image_integration ./internal/fsbrowser -run 'TestImageViewerRequiredNativeFormats|TestImageViewerPanorama' -count=1 -v
