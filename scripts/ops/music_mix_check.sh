#!/bin/bash
# Checks the background music mix (#334) with the FFmpeg production runs. Read-only on the
# repository and on AWS.
#
# Builds the story render image from backend/cmd/storyrender/Dockerfile (the image the story video
# worker runs) and runs the music tests of internal/audiomix and internal/storyvideo with that
# image's FFmpeg doing the mixing and the rendering. The tests make their input files with the
# FFmpeg on this machine and measure the results:
#   - the music dips 10 to 12 dB while the voice speaks, at voice levels 22 dB apart;
#   - the voice comes out sample for sample as it went in;
#   - a short track loops without a gap in WAV, MP3 and AAC, including AAC with end padding;
#   - the 1 s fade in, the 2 s fade out, the 25% volume and the loudness correction;
#   - whole story videos (a story, a chat with its sound cues) with music: one mono 48 kHz AAC
#     track, the right length, the narration and the cues within 0.5 dB of a render without music,
#     and a 10 to 12 dB dip under speech in the finished MP4.
#
# Needs: docker, go, ffmpeg and ffprobe on this machine (with flite, for the test speech).
#
#   scripts/ops/music_mix_check.sh
#   IMAGE=<existing image> scripts/ops/music_mix_check.sh   # skip the build, test that image
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"

if [ -z "${IMAGE:-}" ]; then
  IMAGE="indifferent-story-render-musiccheck:local"
  echo "== building the story render image"
  docker build --platform linux/amd64 -q -f "$ROOT/backend/cmd/storyrender/Dockerfile" -t "$IMAGE" "$ROOT/backend" >/dev/null
fi
VERSION="$(docker run --rm --entrypoint ffmpeg "$IMAGE" -hide_banner -version)"
echo "== FFmpeg in $IMAGE: ${VERSION%%$'\n'*}"
FILTERS="$(docker run --rm --entrypoint ffmpeg "$IMAGE" -hide_banner -filters 2>/dev/null)"
for f in sidechaincompress acrossfade aloop alimiter agate ebur128; do
  grep -q " $f " <<<"$FILTERS" || { echo "FAIL: the image's FFmpeg has no $f filter"; exit 1; }
done

echo "== mixing and rendering with the image's FFmpeg"
cd "$ROOT/backend"
AUDIOMIX_FFMPEG_IMAGE="$IMAGE" go test -count=1 -v -run 'TestRender|TestFilters|TestLoudness' ./internal/audiomix 2>&1 |
  grep -E '^(--- |ok|FAIL|PASS)|render_test.go'
AUDIOMIX_FFMPEG_IMAGE="$IMAGE" go test -count=1 -v -run 'TestRenderMusic|TestGoldenArgs|Music' ./internal/storyvideo 2>&1 |
  grep -E '^(--- |ok|FAIL|PASS)|music_render_test.go'
echo "== all music checks passed"
