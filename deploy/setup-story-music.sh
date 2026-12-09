#!/bin/bash
# Infrastructure for background music on story videos (#334). Dry run unless
# --apply. Nothing here turns the feature on by itself.
#
# The code is in backend/internal/music, backend/internal/audiomix, the story
# video API and the story render worker. This script does the four things around
# it:
#
#   1. Lifecycle   expire unattached music uploads (storyvideo-music/) after 7
#                  days. Once a track is attached, the API copies it under the
#                  job's own prefix (storyvideo/<user>/<job>/music.<ext>), where
#                  the finished video and its music live until the video is
#                  deleted. The worker reads that copy, so the lifecycle can
#                  never take a track away during a render. MERGED into the
#                  bucket's existing rules; refused if any rule could expire a
#                  finished video, an attached track, or this prefix sooner.
#   2. API role    let the API read an upload and copy it under the job's
#                  prefix. The role already has wider S3 access; this policy
#                  states exactly what the feature needs, for an audit.
#   3. Task role   let the story render task read story-preview/ (the voice
#                  takes) if it is not already there. Music itself needs no new
#                  permission: it is read from the output prefix the task already
#                  has. This step only reports that.
#   4. --enable    set STORY_MUSIC_ENABLED=true on the API Lambda (or false with
#                  --disable). Off by default: the music routes answer 503, a
#                  start with music is refused, and the limits say nothing about
#                  music. The Lambda's environment holds secrets, so it is read
#                  and written back through a private file and only that key is
#                  changed; values are never printed.
#
# A library provider is configuration, not part of this script's default run:
#   --library-provider pixabay --library-manifest-key <key>
# sets MUSIC_LIBRARY_PROVIDER and MUSIC_LIBRARY_MANIFEST_KEY with --enable. The
# manifest is validated by the API at start, and the catalog must allow a
# track through a platform before ordinary users can be offered it.
#
# Usage:
#   bash deploy/setup-story-music.sh                          # show the plan
#   bash deploy/setup-story-music.sh --apply                  # lifecycle + IAM
#   bash deploy/setup-story-music.sh --apply --enable         # also switch it on
#   bash deploy/setup-story-music.sh --apply --enable \
#     --library-provider <name> --library-manifest-key <key>
#   bash deploy/setup-story-music.sh --disable --apply        # switch it off
#
# Undo:
#   lifecycle: put the configuration saved in
#     /tmp/story-music-lifecycle-before.json back
#   IAM: aws iam delete-role-policy --role-name indifferent-fun-lambda-role \
#          --policy-name indifferent-fun-api-story-music
#   switch: bash deploy/setup-story-music.sh --disable --apply
set -euo pipefail
REGION="ap-south-1"
PROJECT="indifferent-fun"
BUCKET="${PROJECT}-assets"
API_FUNCTION="${PROJECT}-api"
API_ROLE="${PROJECT}-lambda-role"
TASK_ROLE="${PROJECT}-story-render-task-role"
POLICY_NAME="${PROJECT}-api-story-music"
PREFIX="storyvideo-music/"
OUT_PREFIX="storyvideo/"
WORK_PREFIX="storyvideo-work/"
RULE_ID="story-music-upload-expiry"
MARKER_RULE_ID="story-music-upload-delete-markers"
APPLY=false
ENABLE=false
DISABLE=false
LIBRARY_PROVIDER=""
LIBRARY_KEY=""
fail() { echo "ERROR: $*" >&2; exit 1; }
while [ $# -gt 0 ]; do
  case "$1" in
    --apply) APPLY=true ;;
    --enable) ENABLE=true ;;
    --disable) DISABLE=true ;;
    --library-provider) shift; LIBRARY_PROVIDER="${1:-}" ;;
    --library-manifest-key) shift; LIBRARY_KEY="${1:-}" ;;
    *) fail "unknown argument: $1" ;;
  esac
  shift
done
$ENABLE && $DISABLE && fail "--enable and --disable together make no sense"
if [ -n "$LIBRARY_PROVIDER$LIBRARY_KEY" ]; then
  [ -n "$LIBRARY_PROVIDER" ] && [ -n "$LIBRARY_KEY" ] || fail "give both --library-provider and --library-manifest-key"
  $ENABLE || fail "library settings are applied with --enable"
fi
# These prefixes must never overlap: one is temporary, one is a job's own.
case "$PREFIX" in "$OUT_PREFIX"*|"$WORK_PREFIX"*) fail "the upload prefix must be outside the story video prefixes" ;;
esac
case "$OUT_PREFIX" in "$PREFIX"*) fail "the upload prefix must not contain the output prefix" ;;
esac
case "$WORK_PREFIX" in "$PREFIX"*) fail "the upload prefix must not contain the working prefix" ;;
esac
act() {
  if $APPLY; then
    "$@"
  else
    echo "  (dry run) would run: $*"
  fi
}
TMP=$(mktemp -d)
chmod 700 "$TMP"
trap 'rm -rf "$TMP"' EXIT
ACCOUNT=$(aws sts get-caller-identity --query Account --output text)
[ -n "$ACCOUNT" ] || fail "could not read the AWS account"
echo "Account: $ACCOUNT"

echo
echo "=== 1. S3 lifecycle: expire unattached uploads under ${PREFIX} after 7 days ==="
aws s3api get-bucket-lifecycle-configuration --bucket "$BUCKET" --region "$REGION" --output json > "$TMP/before.json"
set +e
NEW=$(RULE_ID="$RULE_ID" MARKER_RULE_ID="$MARKER_RULE_ID" PREFIX="$PREFIX" OUT="$OUT_PREFIX" WORK="$WORK_PREFIX" python3 - "$TMP/before.json" <<'PY'
import json, os, sys
cfg = json.load(open(sys.argv[1]))
rules = cfg.get("Rules", [])
rid, mid, prefix, out, work = (os.environ[k] for k in ("RULE_ID", "MARKER_RULE_ID", "PREFIX", "OUT", "WORK"))
mine = [r for r in rules if r.get("ID") in (rid, mid)]

def prefix_of(rule):
    f = rule.get("Filter")
    if f is None:
        return rule.get("Prefix", "")
    if "Prefix" in f:
        return f["Prefix"]
    if "And" in f:
        return f["And"].get("Prefix", "")
    return ""  # a tag, a size or no filter: it may cover any object

def expires_current(rule):
    # Removing an expired delete marker, or expiring versions that are no
    # longer current, never touches an object anyone can read.
    e = rule.get("Expiration") or {}
    return "Days" in e or "Date" in e
# A rule that reaches outside its own prefix must not expire these objects, and
# no rule may shorten or lengthen their 7 days.
for r in rules:
    if r.get("ID") in (rid, mid):
        continue
    p = prefix_of(r)
    if p and prefix.startswith(p):
        raise SystemExit("REFUSE an existing rule %s (prefix %r) also covers %s" % (r.get("ID"), p, prefix))
    if not p and (expires_current(r) or any(k in r for k in ("Transition", "Transitions", "NoncurrentVersionTransitions"))):
        raise SystemExit("REFUSE an existing rule %s applies to the whole bucket, which includes %s" % (r.get("ID"), prefix))
    if p != out and out.startswith(p) and expires_current(r):
        raise SystemExit("REFUSE an existing rule %s expires finished videos under %s" % (r.get("ID"), out))
    if p != work and work.startswith(p) and expires_current(r):
        raise SystemExit("REFUSE an existing rule %s expires working files under %s" % (r.get("ID"), work))
want = [
    {
        "ID": rid, "Status": "Enabled", "Filter": {"Prefix": prefix},
        "Expiration": {"Days": 7},
        "NoncurrentVersionExpiration": {"NoncurrentDays": 1},
        "AbortIncompleteMultipartUpload": {"DaysAfterInitiation": 1},
    },
    {
        "ID": mid, "Status": "Enabled", "Filter": {"Prefix": prefix},
        "Expiration": {"ExpiredObjectDeleteMarker": True},
    },
]
changed = False
for w in want:
    if not any(r == w for r in rules):
        changed = True
if not changed:
    print("EXISTS")
else:
    rules = [r for r in rules if r.get("ID") not in (rid, mid)] + want
    cfg["Rules"] = rules
    print(json.dumps({"Rules": rules}))
PY
)
RC=$?
set -e
[ $RC -eq 0 ] || fail "the lifecycle rule is not safe here (see above)"
if [ "$NEW" = "EXISTS" ]; then
  echo "the 7-day rules for ${PREFIX} are already there."
else
  echo "adding ${RULE_ID}: objects under ${PREFIX} expire after 7 days."
  echo "keeping existing rules: $(python3 -c 'import json,sys; print(", ".join(r.get("ID","?") for r in json.load(open(sys.argv[1]))["Rules"]))' "$TMP/before.json")"
  echo "$NEW" > "$TMP/after.json"
  MIN_SIZE=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("TransitionDefaultMinimumObjectSize", ""))' "$TMP/before.json")
  if $APPLY; then
    cp "$TMP/before.json" /tmp/story-music-lifecycle-before.json
    SIZE_ARGS=()
    [ -z "$MIN_SIZE" ] || SIZE_ARGS=(--transition-default-minimum-object-size "$MIN_SIZE")
    aws s3api put-bucket-lifecycle-configuration --bucket "$BUCKET" --region "$REGION" \
      --lifecycle-configuration "file://$TMP/after.json" ${SIZE_ARGS[@]+"${SIZE_ARGS[@]}"}
    echo "done; the previous configuration is saved in /tmp/story-music-lifecycle-before.json"
  else
    echo "  (dry run) would write the configuration above"
  fi
fi

echo
echo "=== 2. API role: read an upload and copy it under a job's prefix ==="
cat > "$TMP/api-policy.json" <<POLICY
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "StoryMusicUploads",
      "Effect": "Allow",
      "Action": ["s3:GetObject", "s3:PutObject"],
      "Resource": "arn:aws:s3:::${BUCKET}/${PREFIX}*"
    },
    {
      "Sid": "StoryMusicCopies",
      "Effect": "Allow",
      "Action": ["s3:GetObject", "s3:PutObject"],
      "Resource": "arn:aws:s3:::${BUCKET}/${OUT_PREFIX}*"
    }
  ]
}
POLICY
if aws iam get-role --role-name "$API_ROLE" >/dev/null 2>&1; then
  act aws iam put-role-policy --role-name "$API_ROLE" --policy-name "$POLICY_NAME" \
    --policy-document "file://$TMP/api-policy.json"
else
  echo "role ${API_ROLE} does not exist; skipping."
fi

echo
echo "=== 3. Render role: music needs no new permission ==="
if aws iam get-role --role-name "$TASK_ROLE" >/dev/null 2>&1; then
  echo "The task role already reads ${OUT_PREFIX}* (the job's music copy) and ${WORK_PREFIX}*."
  echo "No write or delete permission is needed for music."
else
  echo "role ${TASK_ROLE} does not exist yet (run deploy/setup-storyvideo.sh first); skipping."
fi

if $ENABLE || $DISABLE; then
  echo
  echo "=== 4. API Lambda: STORY_MUSIC_ENABLED ==="
  VALUE=true
  $DISABLE && VALUE=false
  REVISION=$(aws lambda get-function-configuration --function-name "$API_FUNCTION" --region "$REGION" --query RevisionId --output text)
  aws lambda get-function-configuration --function-name "$API_FUNCTION" --region "$REGION" --query 'Environment.Variables' --output json > "$TMP/env.json"
  chmod 600 "$TMP/env.json"
  VALUE="$VALUE" LIBRARY_PROVIDER="$LIBRARY_PROVIDER" LIBRARY_KEY="$LIBRARY_KEY" python3 - "$TMP/env.json" "$TMP/env-new.json" <<'PY'
import json, os, sys
env = json.load(open(sys.argv[1]))
env["STORY_MUSIC_ENABLED"] = os.environ["VALUE"]
if os.environ["LIBRARY_PROVIDER"]:
    env["MUSIC_LIBRARY_PROVIDER"] = os.environ["LIBRARY_PROVIDER"]
    env["MUSIC_LIBRARY_MANIFEST_KEY"] = os.environ["LIBRARY_KEY"]
elif os.environ["VALUE"] == "false":
    env.pop("MUSIC_LIBRARY_PROVIDER", None)
    env.pop("MUSIC_LIBRARY_MANIFEST_KEY", None)
json.dump({"Variables": env}, open(sys.argv[2], "w"))
print("environment has %d variables after the change; only the music settings differ" % len(env))
PY
  chmod 600 "$TMP/env-new.json"
  if $APPLY; then
    aws lambda update-function-configuration --function-name "$API_FUNCTION" --region "$REGION" \
      --revision-id "$REVISION" --environment "file://$TMP/env-new.json" --query 'LastUpdateStatus' --output text
    aws lambda wait function-updated --function-name "$API_FUNCTION" --region "$REGION"
    echo "done. The story render image must be deployed before music can be used."
  else
    echo "  (dry run) would set STORY_MUSIC_ENABLED=$VALUE"
  fi
fi