#!/bin/bash
set -euo pipefail

# Promotional email infrastructure (issue #370, part 2)
# =====================================================
#
# Creates or updates, in this order:
#
#   1. DynamoDB table   indifferent-fun-marketing: one item per scheduled email,
#                       a sparse due-index (dueShard, dueAt), TTL on expiresAt,
#                       deletion protection and point-in-time recovery
#   2. SES config set   indifferent-marketing, separate from job notifications:
#                       reputation metrics on, bounces and complaints added to the
#                       account suppression list, and a CloudWatch event
#                       destination counting sends, deliveries, bounces,
#                       complaints and rejects per "campaign" message tag
#   3. CloudWatch       alarms on marketing bounce and complaint rates, failed
#                       campaign emails and worker errors, to the existing alerts
#                       topic indifferent-fun-email-alerts
#   4. IAM role         indifferent-fun-campaigns-role (least privilege)
#   5. Lambda           indifferent-fun-campaigns (built from ./backend/cmd/campaigns),
#                       one run at a time (reserved concurrency 1)
#   6. EventBridge      indifferent-fun-campaigns-schedule: runs the worker every
#                       5 minutes. No API Gateway route exists for it.
#   6b. Complaints      SNS topic indifferent-fun-marketing-feedback, which the
#                       marketing config set publishes complaints to, and the Lambda
#                       indifferent-fun-marketing-feedback (./backend/cmd/marketingfeedback)
#                       that unsubscribes the account that complained and cancels
#                       what was scheduled for it
#   7. API Lambda       indifferent-fun-api gets MARKETING_TABLE and the signing
#                       key, and its role may schedule and cancel messages: a new
#                       account that opted in gets the welcome sequence, and an
#                       unsubscribe (link, mail client button or Settings) cancels
#                       what was scheduled. For release announcements it also gets
#                       GITHUB_WEBHOOK_SECRET, GITHUB_REPOSITORY and ADMIN_USER_IDS
#
# Release announcements: POST https://api.indifferent.fun/webhooks/github turns a
# published GitHub release into a draft. The script makes the webhook secret
# (/indifferent-fun/campaigns/GITHUB_WEBHOOK_SECRET) but does NOT add the webhook
# to the repository: that is a change to the GitHub repository, done by hand once
# (the steps are printed at the end). Admins, who edit, approve and send drafts at
# /admin/announcements, are the user ids given with --admin-user-ids; a re-run
# keeps the list the API already has. Announcements are only emailed in live mode.
#
#
# Unsubscribe links are signed with one key, kept as the SSM SecureString
# /indifferent-fun/campaigns/UNSUBSCRIBE_SIGNING_KEY (made on the first --apply)
# and copied into both Lambdas. It is never printed or passed as an argument.
# Making a new one (delete the parameter, re-run) breaks every link already sent.
#
# NOTHING IS SENT BY DEFAULT. A new worker starts with CAMPAIGNS_MODE=off, and a
# re-run keeps whatever mode the live function has. The mode changes only when
# asked for:
#
#   --mode off                     stop sending
#   --mode allowlist --test-recipients you@example.com,other@example.com
#                                  send only to those addresses (each must also
#                                  have opted in and confirmed its address)
#   --mode live --confirm-live     send to everyone who opted in
#
# Once the API has MARKETING_TABLE (step 7), each new account that ticked the box
# gets the five welcome emails scheduled: at sign-up with Google, when the
# address is confirmed with email and password. They wait in the table while
# the mode is off, and any more than two days late are skipped, not sent.
#
# Prerequisites: the SES identity for indifferent.fun is verified
# (deploy/setup-ses-identity.sh) and the alerts topic exists
# (deploy/setup-notifications.sh).
#
# Usage:
#   bash deploy/setup-campaigns.sh                 # dry run: read-only calls, prints the plan
#   bash deploy/setup-campaigns.sh --apply         # makes the changes (mode stays as it is, off when new)
#   bash deploy/setup-campaigns.sh --apply --mode allowlist --test-recipients you@example.com
#
# Safety:
#   - Idempotent: every step reads current state first; re-running is safe.
#   - The dry run only makes read calls and builds the Lambda locally.
#   - Live mode needs --confirm-live as well as --mode live, and the preflight
#     refuses it while the SES account is still in the sandbox.
#
# Undo:
#   aws events remove-targets --rule indifferent-fun-campaigns-schedule --ids campaigns --region ap-south-1
#   aws events delete-rule --name indifferent-fun-campaigns-schedule --region ap-south-1
#   aws lambda delete-function --function-name indifferent-fun-campaigns --region ap-south-1
#   aws iam delete-role-policy --role-name indifferent-fun-campaigns-role --policy-name indifferent-fun-campaigns-permissions
#   aws iam detach-role-policy --role-name indifferent-fun-campaigns-role --policy-arn arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole
#   aws iam delete-role --role-name indifferent-fun-campaigns-role
#   aws cloudwatch delete-alarms --region ap-south-1 --alarm-names indifferent-fun-marketing-bounce-rate \
#       indifferent-fun-marketing-complaint-rate indifferent-fun-campaigns-failed indifferent-fun-campaigns-errors
#   aws sesv2 delete-configuration-set --configuration-set-name indifferent-marketing --region ap-south-1
#   aws iam delete-role-policy --role-name indifferent-fun-lambda-role --policy-name indifferent-fun-api-marketing
#   Remove MARKETING_TABLE and UNSUBSCRIBE_SIGNING_KEY from indifferent-fun-api's environment (POST /unsubscribe then answers 503)
#   aws ssm delete-parameter --name /indifferent-fun/campaigns/UNSUBSCRIBE_SIGNING_KEY --region ap-south-1
#   aws ssm delete-parameter --name /indifferent-fun/campaigns/GITHUB_WEBHOOK_SECRET --region ap-south-1
#   aws sesv2 delete-configuration-set-event-destination --configuration-set-name indifferent-marketing --event-destination-name complaints --region ap-south-1
#   aws lambda delete-function --function-name indifferent-fun-marketing-feedback --region ap-south-1
#   aws sns delete-topic --topic-arn arn:aws:sns:ap-south-1:<account>:indifferent-fun-marketing-feedback --region ap-south-1
#   (and the role indifferent-fun-marketing-feedback-role, as for the worker's role above)
#   Remove the webhook in the repository's settings on GitHub.
#   The table has deletion protection; to delete it on purpose:
#   aws dynamodb update-table --table-name indifferent-fun-marketing --no-deletion-protection-enabled --region ap-south-1
#   aws dynamodb delete-table --table-name indifferent-fun-marketing --region ap-south-1

REGION="ap-south-1"
PROJECT="indifferent-fun"
DOMAIN="indifferent.fun"

# The address promotional email comes from. Kept apart from notifications@ so
# that people (and mail filters) can tell the two kinds of email apart.
FROM_ADDRESS="Indifferent <hello@${DOMAIN}>"
REPLY_TO="support@${DOMAIN}"
SEND_RATE_PER_SECOND="5"

TABLE="${PROJECT}-marketing"
USERS_TABLE="${PROJECT}-users"
CONFIG_SET="indifferent-marketing"
EVENT_DESTINATION="campaign-metrics"
FUNCTION="${PROJECT}-campaigns"
ROLE_NAME="${PROJECT}-campaigns-role"
POLICY_NAME="${PROJECT}-campaigns-permissions"
RULE="${PROJECT}-campaigns-schedule"
SCHEDULE="rate(5 minutes)"
TOPIC_NAME="${PROJECT}-email-alerts"
FEEDBACK_TOPIC="${PROJECT}-marketing-feedback"
FEEDBACK_FUNCTION="${PROJECT}-marketing-feedback"
FEEDBACK_ROLE="${PROJECT}-marketing-feedback-role"
FEEDBACK_POLICY="${PROJECT}-marketing-feedback-permissions"
COMPLAINT_DESTINATION="complaints"
KEY_PARAM="/${PROJECT}/campaigns/UNSUBSCRIBE_SIGNING_KEY"
WEBHOOK_PARAM="/${PROJECT}/campaigns/GITHUB_WEBHOOK_SECRET"
GITHUB_REPOSITORY="RahulKumar1119/indifferent"
WEBHOOK_URL="https://api.${DOMAIN}/webhooks/github"
API_FUNCTION="${PROJECT}-api"
API_ROLE="${PROJECT}-lambda-role"
API_POLICY="${PROJECT}-api-marketing"

BOUNCE_THRESHOLD="0.02"
COMPLAINT_THRESHOLD="0.0005"
FAILED_THRESHOLD="5"
ERROR_THRESHOLD="3"

APPLY=false
NEW_MODE=""
NEW_RECIPIENTS=""
RECIPIENTS_GIVEN=false
CONFIRM_LIVE=false
NEW_ADMINS=""
ADMINS_GIVEN=false
while [ $# -gt 0 ]; do
  case "$1" in
    --apply) APPLY=true ;;
    --mode)
      [ $# -ge 2 ] || { echo "--mode needs a value: off, allowlist or live" >&2; exit 1; }
      NEW_MODE="$2"; shift ;;
    --test-recipients)
      [ $# -ge 2 ] || { echo "--test-recipients needs a comma-separated list" >&2; exit 1; }
      NEW_RECIPIENTS="$2"; RECIPIENTS_GIVEN=true; shift ;;
    --confirm-live) CONFIRM_LIVE=true ;;
    --admin-user-ids)
      [ $# -ge 2 ] || { echo "--admin-user-ids needs a comma-separated list of user ids" >&2; exit 1; }
      NEW_ADMINS="$2"; ADMINS_GIVEN=true; shift ;;
    *) echo "Unknown argument: $1" >&2; exit 1 ;;
  esac
  shift
done

case "$NEW_MODE" in
  ""|off|allowlist|live) ;;
  *) echo "--mode must be off, allowlist or live (got: ${NEW_MODE})" >&2; exit 1 ;;
esac
if [ "$NEW_MODE" = "live" ] && ! $CONFIRM_LIVE; then
  echo "--mode live sends promotional email to every opted-in user. Add --confirm-live if that is what you mean." >&2
  exit 1
fi
if $RECIPIENTS_GIVEN; then
  # Addresses only: no spaces, one @ each. They become a Lambda environment value.
  IFS=',' read -r -a _addrs <<< "$NEW_RECIPIENTS"
  for a in "${_addrs[@]}"; do
    if ! [[ "$a" =~ ^[^@[:space:],]+@[^@[:space:],]+\.[^@[:space:],]+$ ]]; then
      echo "Not an email address in --test-recipients: '${a}'" >&2
      exit 1
    fi
  done
fi

if $ADMINS_GIVEN; then
  # User ids: UUIDs for email sign-ups, digits for Google. Nothing else.
  IFS=',' read -r -a _ids <<< "$NEW_ADMINS"
  for a in "${_ids[@]}"; do
    if ! [[ "$a" =~ ^[A-Za-z0-9-]{1,64}$ ]]; then
      echo "Not a user id in --admin-user-ids: '${a}'" >&2
      exit 1
    fi
  done
fi

ACCOUNT_ID=$(aws sts get-caller-identity --query Account --output text)
IDENTITY_ARN="arn:aws:ses:${REGION}:${ACCOUNT_ID}:identity/${DOMAIN}"
CONFIG_SET_ARN="arn:aws:ses:${REGION}:${ACCOUNT_ID}:configuration-set/${CONFIG_SET}"
TABLE_ARN="arn:aws:dynamodb:${REGION}:${ACCOUNT_ID}:table/${TABLE}"
USERS_TABLE_ARN="arn:aws:dynamodb:${REGION}:${ACCOUNT_ID}:table/${USERS_TABLE}"
ROLE_ARN="arn:aws:iam::${ACCOUNT_ID}:role/${ROLE_NAME}"
FUNCTION_ARN="arn:aws:lambda:${REGION}:${ACCOUNT_ID}:function:${FUNCTION}"
RULE_ARN="arn:aws:events:${REGION}:${ACCOUNT_ID}:rule/${RULE}"
TOPIC_ARN="arn:aws:sns:${REGION}:${ACCOUNT_ID}:${TOPIC_NAME}"
FEEDBACK_TOPIC_ARN="arn:aws:sns:${REGION}:${ACCOUNT_ID}:${FEEDBACK_TOPIC}"
FEEDBACK_ROLE_ARN="arn:aws:iam::${ACCOUNT_ID}:role/${FEEDBACK_ROLE}"
FEEDBACK_FUNCTION_ARN="arn:aws:lambda:${REGION}:${ACCOUNT_ID}:function:${FEEDBACK_FUNCTION}"

BACKEND_DIR="$(cd "$(dirname "$0")/../backend" && pwd)"
TMP="$(mktemp -d)"
mkdir -p "$TMP/feedback"
trap 'rm -rf "$TMP"' EXIT

if $APPLY; then
  echo "MODE: apply (changes will be made in account ${ACCOUNT_ID}, ${REGION})"
else
  echo "MODE: dry run (read-only; nothing will be created or changed)"
fi
echo

act() {
  local what="$1"
  shift
  if $APPLY; then
    echo ">> ${what}"
    "$@"
  else
    echo "[dry-run] would: ${what}"
  fi
}

# ---------------------------------------------------------------------------
echo "=== 0. Preflight ==="
VERIFIED=$(aws sesv2 get-email-identity --email-identity "$DOMAIN" --region "$REGION" \
  --query 'VerifiedForSendingStatus' --output text 2>/dev/null || echo "missing")
if [ "$VERIFIED" != "True" ]; then
  echo "ERROR: ${DOMAIN} is not a verified SES identity in ${REGION} (status: ${VERIFIED})." >&2
  echo "Run deploy/setup-ses-identity.sh first." >&2
  exit 1
fi
echo "SES identity ${DOMAIN}: verified for sending."

read -r PRODUCTION MAX_24H MAX_RATE SENT_24H SENDING_ENABLED < <(aws sesv2 get-account --region "$REGION" \
  --query '[ProductionAccessEnabled, SendQuota.Max24HourSend, SendQuota.MaxSendRate, SendQuota.SentLast24Hours, SendingEnabled]' \
  --output text)
echo "SES account: production access ${PRODUCTION}, sending enabled ${SENDING_ENABLED}"
echo "SES quota: ${MAX_24H} per 24 hours (${SENT_24H} used), ${MAX_RATE} per second; campaigns use ${SEND_RATE_PER_SECOND} per second"
if [ "$PRODUCTION" != "True" ]; then
  echo "NOTE: SES is in the sandbox: only verified addresses can receive mail. Allowlist mode works for verified test addresses."
  if [ "$NEW_MODE" = "live" ]; then
    echo "ERROR: refusing --mode live while SES is in the sandbox." >&2
    exit 1
  fi
fi
if python3 -c "import sys; sys.exit(0 if float('${SEND_RATE_PER_SECOND}') < float('${MAX_RATE}') else 1)"; then
  :
else
  echo "ERROR: SEND_RATE_PER_SECOND (${SEND_RATE_PER_SECOND}) must stay under the SES MaxSendRate (${MAX_RATE}), which job notifications share." >&2
  exit 1
fi

if aws sns get-topic-attributes --topic-arn "$TOPIC_ARN" --region "$REGION" >/dev/null 2>&1; then
  echo "Alerts topic ${TOPIC_NAME}: exists."
else
  echo "ERROR: the alerts topic ${TOPIC_NAME} does not exist. Run deploy/setup-notifications.sh first." >&2
  exit 1
fi

# ---------------------------------------------------------------------------
echo
echo "=== 1. DynamoDB table ${TABLE} ==="
if aws dynamodb describe-table --table-name "$TABLE" --region "$REGION" >/dev/null 2>&1; then
  echo "Table exists."
  INDEX=$(aws dynamodb describe-table --table-name "$TABLE" --region "$REGION" \
    --query "Table.GlobalSecondaryIndexes[?IndexName=='due-index'].IndexName | [0]" --output text)
  if [ "$INDEX" != "due-index" ]; then
    echo "ERROR: ${TABLE} exists without the due-index. Refusing to guess; inspect it by hand." >&2
    exit 1
  fi
else
  act "create table ${TABLE} (PK/SK, due-index on dueShard/dueAt, on-demand, deletion protection)" \
    aws dynamodb create-table --table-name "$TABLE" \
    --attribute-definitions AttributeName=PK,AttributeType=S AttributeName=SK,AttributeType=S \
    AttributeName=dueShard,AttributeType=S AttributeName=dueAt,AttributeType=S \
    --key-schema AttributeName=PK,KeyType=HASH AttributeName=SK,KeyType=RANGE \
    --global-secondary-indexes 'IndexName=due-index,KeySchema=[{AttributeName=dueShard,KeyType=HASH},{AttributeName=dueAt,KeyType=RANGE}],Projection={ProjectionType=ALL}' \
    --billing-mode PAY_PER_REQUEST --deletion-protection-enabled \
    --region "$REGION" --query 'TableDescription.TableStatus' --output text
  act "wait for ${TABLE} to become active" \
    aws dynamodb wait table-exists --table-name "$TABLE" --region "$REGION"
fi

TTL=$(aws dynamodb describe-time-to-live --table-name "$TABLE" --region "$REGION" \
  --query 'TimeToLiveDescription.TimeToLiveStatus' --output text 2>/dev/null || echo "DISABLED")
if [ "$TTL" = "ENABLED" ] || [ "$TTL" = "ENABLING" ]; then
  echo "TTL on expiresAt: ${TTL}."
else
  act "turn on TTL (expiresAt): message records are deleted about 400 days after their send time" \
    aws dynamodb update-time-to-live --table-name "$TABLE" \
    --time-to-live-specification Enabled=true,AttributeName=expiresAt --region "$REGION"
fi

PITR=$(aws dynamodb describe-continuous-backups --table-name "$TABLE" --region "$REGION" \
  --query 'ContinuousBackupsDescription.PointInTimeRecoveryDescription.PointInTimeRecoveryStatus' \
  --output text 2>/dev/null || echo "DISABLED")
if [ "$PITR" = "ENABLED" ]; then
  echo "Point-in-time recovery: on."
else
  act "turn on point-in-time recovery for ${TABLE}" \
    aws dynamodb update-continuous-backups --table-name "$TABLE" \
    --point-in-time-recovery-specification PointInTimeRecoveryEnabled=true --region "$REGION"
fi

# ---------------------------------------------------------------------------
echo
echo "=== 2. SES configuration set ${CONFIG_SET} ==="
if aws sesv2 get-configuration-set --configuration-set-name "$CONFIG_SET" --region "$REGION" >/dev/null 2>&1; then
  echo "Configuration set exists."
else
  act "create configuration set ${CONFIG_SET} (reputation metrics on, bounces and complaints suppressed)" \
    aws sesv2 create-configuration-set --configuration-set-name "$CONFIG_SET" \
    --reputation-options ReputationMetricsEnabled=true \
    --sending-options SendingEnabled=true \
    --suppression-options SuppressedReasons=BOUNCE,COMPLAINT \
    --region "$REGION"
fi

cat > "$TMP/destination.json" <<EOF
{
  "Enabled": true,
  "MatchingEventTypes": ["SEND", "DELIVERY", "BOUNCE", "COMPLAINT", "REJECT", "RENDERING_FAILURE"],
  "CloudWatchDestination": {
    "DimensionConfigurations": [
      {"DimensionName": "campaign", "DimensionValueSource": "MESSAGE_TAG", "DefaultDimensionValue": "none"}
    ]
  }
}
EOF
HAS_DEST=$(aws sesv2 get-configuration-set-event-destinations --configuration-set-name "$CONFIG_SET" --region "$REGION" \
  --query "EventDestinations[?Name=='${EVENT_DESTINATION}'].Name | [0]" --output text 2>/dev/null || echo "None")
if [ "$HAS_DEST" = "$EVENT_DESTINATION" ]; then
  act "update event destination ${EVENT_DESTINATION} (CloudWatch, by campaign tag)" \
    aws sesv2 update-configuration-set-event-destination --configuration-set-name "$CONFIG_SET" \
    --event-destination-name "$EVENT_DESTINATION" --event-destination "file://${TMP}/destination.json" --region "$REGION"
else
  act "add event destination ${EVENT_DESTINATION} (CloudWatch: sends, deliveries, bounces, complaints, rejects by campaign)" \
    aws sesv2 create-configuration-set-event-destination --configuration-set-name "$CONFIG_SET" \
    --event-destination-name "$EVENT_DESTINATION" --event-destination "file://${TMP}/destination.json" --region "$REGION"
fi

# ---------------------------------------------------------------------------
echo
echo "=== 3. CloudWatch alarms ==="
put_alarm() {
  local name="$1" namespace="$2" metric="$3" statistic="$4" threshold="$5" description="$6"
  shift 6
  local dims=()
  if [ $# -gt 0 ]; then
    dims=(--dimensions "$@")
  fi
  act "put alarm ${name} (${metric} >= ${threshold})" \
    aws cloudwatch put-metric-alarm --alarm-name "$name" --alarm-description "$description" \
    --namespace "$namespace" --metric-name "$metric" "${dims[@]}" \
    --statistic "$statistic" --period 3600 --evaluation-periods 1 \
    --threshold "$threshold" --comparison-operator GreaterThanOrEqualToThreshold \
    --treat-missing-data notBreaching --alarm-actions "$TOPIC_ARN" --region "$REGION"
}
put_alarm "${PROJECT}-marketing-bounce-rate" "AWS/SES" "Reputation.BounceRate" Average "$BOUNCE_THRESHOLD" \
  "Bounce rate of promotional email is high. Pause campaigns (--mode off) and find the cause; SES reviews accounts above 10%." \
  "Name=ses:configuration-set,Value=${CONFIG_SET}"
put_alarm "${PROJECT}-marketing-complaint-rate" "AWS/SES" "Reputation.ComplaintRate" Average "$COMPLAINT_THRESHOLD" \
  "Complaint rate of promotional email is high. Pause campaigns (--mode off); SES reviews accounts above 0.5%." \
  "Name=ses:configuration-set,Value=${CONFIG_SET}"
put_alarm "${PROJECT}-campaigns-failed" "Indifferent/Campaigns" "Failed" Sum "$FAILED_THRESHOLD" \
  "Campaign emails are failing (rejected, out of attempts, missing template or unsubscribe link). See the worker's logs."
put_alarm "${PROJECT}-campaigns-errors" "AWS/Lambda" "Errors" Sum "$ERROR_THRESHOLD" \
  "The campaign worker cannot read its queue. Scheduled emails are waiting." \
  "Name=FunctionName,Value=${FUNCTION}"
put_alarm "${PROJECT}-marketing-feedback-errors" "AWS/Lambda" "Errors" Sum "$ERROR_THRESHOLD" \
  "Complaints are not unsubscribing accounts. SES still suppresses the addresses; SNS retries the messages." \
  "Name=FunctionName,Value=${FEEDBACK_FUNCTION}"

# ---------------------------------------------------------------------------
echo
echo "=== 4. IAM role ${ROLE_NAME} ==="
cat > "$TMP/trust.json" <<EOF
{
  "Version": "2012-10-17",
  "Statement": [{"Effect": "Allow", "Principal": {"Service": "lambda.amazonaws.com"}, "Action": "sts:AssumeRole"}]
}
EOF
cat > "$TMP/permissions.json" <<EOF
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "SendFromVerifiedDomainThroughMarketingConfigSet",
      "Effect": "Allow",
      "Action": "ses:SendEmail",
      "Resource": ["${IDENTITY_ARN}", "${CONFIG_SET_ARN}"]
    },
    {
      "Sid": "CheckSuppressionList",
      "Effect": "Allow",
      "Action": "ses:GetSuppressedDestination",
      "Resource": "*"
    },
    {
      "Sid": "ReadProfilesAndFindTheAudience",
      "Effect": "Allow",
      "Action": ["dynamodb:GetItem", "dynamodb:Scan"],
      "Resource": "${USERS_TABLE_ARN}"
    },
    {
      "Sid": "WorkTheQueueAndScheduleAnnouncements",
      "Effect": "Allow",
      "Action": ["dynamodb:GetItem", "dynamodb:PutItem", "dynamodb:UpdateItem", "dynamodb:Query"],
      "Resource": ["${TABLE_ARN}", "${TABLE_ARN}/index/due-index"]
    }
  ]
}
EOF
ROLE_CREATED=false
if aws iam get-role --role-name "$ROLE_NAME" >/dev/null 2>&1; then
  echo "Role exists."
else
  act "create role ${ROLE_NAME}" \
    aws iam create-role --role-name "$ROLE_NAME" --assume-role-policy-document "file://${TMP}/trust.json" \
    --description "Campaign worker: send promotional email from ${DOMAIN}" --query 'Role.Arn' --output text
  act "attach AWSLambdaBasicExecutionRole (CloudWatch Logs)" \
    aws iam attach-role-policy --role-name "$ROLE_NAME" \
    --policy-arn arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole
  ROLE_CREATED=true
fi
act "put inline policy ${POLICY_NAME} (SES send via ${CONFIG_SET}, suppression lookups, profile reads, queue updates)" \
  aws iam put-role-policy --role-name "$ROLE_NAME" --policy-name "$POLICY_NAME" \
  --policy-document "file://${TMP}/permissions.json"

# ---------------------------------------------------------------------------
echo
echo "=== 4b. Secrets: the unsubscribe signing key and the GitHub webhook secret ==="
# ensure_secret PARAM FILE WHAT: makes PARAM a random 32-byte hex SecureString if
# it does not exist, and leaves its value in FILE (private). Never printed or
# passed as an argument. A dry run on a new account uses a placeholder.
ensure_secret() {
  local param="$1" file="$2" what="$3" type
  type=$(aws ssm get-parameter --name "$param" --region "$REGION" --query 'Parameter.Type' --output text 2>/dev/null || echo "missing")
  case "$type" in
    SecureString) echo "${param}: exists (SecureString)." ;;
    missing)
      put_secret() {
        (umask 077 && openssl rand -hex 32 | tr -d '\n' >"$file")
        aws ssm put-parameter --name "$param" --type SecureString --description "$what (#370)" \
          --value "file://${file}" --region "$REGION" --query 'Version' --output text
      }
      act "create a random 32-byte ${what} as the SecureString ${param}" put_secret ;;
    *)
      echo "ERROR: ${param} exists as ${type}, not SecureString. Replace it before running this." >&2
      exit 1 ;;
  esac
  if $APPLY || [ "$type" = "SecureString" ]; then
    aws ssm get-parameter --name "$param" --with-decryption --region "$REGION" \
      --query 'Parameter.Value' --output text | (umask 077 && tr -d '\n' >"$file")
    if ! [[ "$(cat "$file")" =~ ^[0-9a-f]{64,}$ ]]; then
      echo "ERROR: ${param} is not a hex key of at least 32 bytes." >&2
      exit 1
    fi
  else
    (umask 077 && printf '%064d' 0 >"$file")
  fi
}
KEY_FILE="$TMP/signing-key"
WEBHOOK_FILE="$TMP/webhook-secret"
ensure_secret "$KEY_PARAM" "$KEY_FILE" "unsubscribe link signing key"
ensure_secret "$WEBHOOK_PARAM" "$WEBHOOK_FILE" "GitHub webhook secret"

# ---------------------------------------------------------------------------
echo
echo "=== 5. Lambda ${FUNCTION} ==="
echo "Building ./cmd/campaigns (linux/amd64)..."
(cd "$BACKEND_DIR" && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o "${TMP}/bootstrap" ./cmd/campaigns)
(cd "$TMP" && zip -q -j campaigns.zip bootstrap)
echo "Built $(du -h "${TMP}/campaigns.zip" | cut -f1) package."

FUNCTION_EXISTS=false
CURRENT_MODE="off"
CURRENT_RECIPIENTS=""
if aws lambda get-function --function-name "$FUNCTION" --region "$REGION" >/dev/null 2>&1; then
  FUNCTION_EXISTS=true
  CURRENT_MODE=$(aws lambda get-function-configuration --function-name "$FUNCTION" --region "$REGION" \
    --query 'Environment.Variables.CAMPAIGNS_MODE' --output text)
  CURRENT_RECIPIENTS=$(aws lambda get-function-configuration --function-name "$FUNCTION" --region "$REGION" \
    --query 'Environment.Variables.CAMPAIGN_TEST_RECIPIENTS' --output text)
  [ "$CURRENT_MODE" = "None" ] && CURRENT_MODE="off"
  [ "$CURRENT_RECIPIENTS" = "None" ] && CURRENT_RECIPIENTS=""
fi
MODE_VALUE="${NEW_MODE:-$CURRENT_MODE}"
RECIPIENTS_VALUE="$CURRENT_RECIPIENTS"
if $RECIPIENTS_GIVEN; then
  RECIPIENTS_VALUE="$NEW_RECIPIENTS"
fi
RECIPIENT_COUNT=$(python3 -c "import sys; print(len([a for a in sys.argv[1].split(',') if a.strip()]))" "$RECIPIENTS_VALUE")
if [ "$MODE_VALUE" = "$CURRENT_MODE" ]; then
  echo "Sending mode: ${MODE_VALUE} (unchanged), ${RECIPIENT_COUNT} test recipient(s)."
else
  echo "Sending mode: ${CURRENT_MODE} -> ${MODE_VALUE}, ${RECIPIENT_COUNT} test recipient(s)."
fi
if [ "$MODE_VALUE" = "allowlist" ] && [ "$RECIPIENT_COUNT" = "0" ]; then
  echo "NOTE: allowlist mode with no test recipients sends nothing; pass --test-recipients."
fi

# The environment holds the signing key, so it goes through a private file.
ENV_FILE_JSON="$TMP/campaigns-env.json"
(umask 077 && MARKETING_TABLE="$TABLE" USERS_TABLE="$USERS_TABLE" SES_CONFIG_SET="$CONFIG_SET" \
  FROM_ADDRESS="$FROM_ADDRESS" REPLY_TO="$REPLY_TO" CAMPAIGNS_MODE="$MODE_VALUE" \
  CAMPAIGN_TEST_RECIPIENTS="$RECIPIENTS_VALUE" SEND_RATE_PER_SECOND="$SEND_RATE_PER_SECOND" \
  python3 - "$KEY_FILE" "$ENV_FILE_JSON" <<'PY'
import json, os, sys
keys = ["MARKETING_TABLE", "USERS_TABLE", "SES_CONFIG_SET", "FROM_ADDRESS", "REPLY_TO",
        "CAMPAIGNS_MODE", "CAMPAIGN_TEST_RECIPIENTS", "SEND_RATE_PER_SECOND"]
env = {k: os.environ[k] for k in keys}
env["UNSUBSCRIBE_SIGNING_KEY"] = open(sys.argv[1]).read().strip()
json.dump({"Variables": env}, open(sys.argv[2], "w"))
PY
)

create_function() {
  if $ROLE_CREATED; then
    echo "Waiting for the new role to propagate..."
    sleep 12
  fi
  local attempt
  for attempt in 1 2 3 4; do
    if aws lambda create-function --function-name "$FUNCTION" --runtime provided.al2023 --handler bootstrap \
      --architectures x86_64 --role "$ROLE_ARN" --zip-file "fileb://${TMP}/campaigns.zip" \
      --memory-size 256 --timeout 240 \
      --description "Sends due promotional emails (welcome sequence, release announcements)" \
      --environment "file://${ENV_FILE_JSON}" --region "$REGION" --query 'FunctionArn' --output text; then
      return 0
    fi
    echo "create-function failed (attempt ${attempt}); retrying in 10s (new roles can take a moment)..."
    sleep 10
  done
  return 1
}

update_function() {
  aws lambda update-function-code --function-name "$FUNCTION" \
    --zip-file "fileb://${TMP}/campaigns.zip" --region "$REGION" --query 'LastModified' --output text
  aws lambda wait function-updated --function-name "$FUNCTION" --region "$REGION"
  aws lambda update-function-configuration --function-name "$FUNCTION" --role "$ROLE_ARN" \
    --timeout 240 --memory-size 256 --environment "file://${ENV_FILE_JSON}" --region "$REGION" --query 'LastModified' --output text
  aws lambda wait function-updated --function-name "$FUNCTION" --region "$REGION"
}

if $FUNCTION_EXISTS; then
  act "update code and configuration of ${FUNCTION} (mode ${MODE_VALUE})" update_function
else
  act "create function ${FUNCTION} (provided.al2023, x86_64, 256 MB, 240 s, mode ${MODE_VALUE})" create_function
fi
act "allow one run at a time (reserved concurrency 1)" \
  aws lambda put-function-concurrency --function-name "$FUNCTION" \
  --reserved-concurrent-executions 1 --region "$REGION"
act "keep worker logs for 30 days" bash -c "
  aws logs create-log-group --log-group-name /aws/lambda/${FUNCTION} --region ${REGION} 2>/dev/null || true
  aws logs put-retention-policy --log-group-name /aws/lambda/${FUNCTION} --retention-in-days 30 --region ${REGION}"

# ---------------------------------------------------------------------------
echo
echo "=== 6. EventBridge schedule ${RULE} (${SCHEDULE}) ==="
act "put rule ${RULE} (${SCHEDULE})" \
  aws events put-rule --name "$RULE" --schedule-expression "$SCHEDULE" --state ENABLED \
  --description "Runs the campaign worker; it sends nothing while CAMPAIGNS_MODE is off" \
  --region "$REGION" --query 'RuleArn' --output text
if aws lambda get-policy --function-name "$FUNCTION" --region "$REGION" --query 'Policy' --output text 2>/dev/null \
  | grep -q "\"${RULE_ARN}\""; then
  echo "EventBridge may already invoke ${FUNCTION}."
else
  act "let only ${RULE} invoke ${FUNCTION}" \
    aws lambda add-permission --function-name "$FUNCTION" --statement-id "${RULE}" \
    --action lambda:InvokeFunction --principal events.amazonaws.com --source-arn "$RULE_ARN" \
    --source-account "$ACCOUNT_ID" --region "$REGION" --output text --query 'Statement'
fi
act "point ${RULE} at ${FUNCTION}" \
  aws events put-targets --rule "$RULE" --targets "Id=campaigns,Arn=${FUNCTION_ARN}" --region "$REGION"

# ---------------------------------------------------------------------------
echo
echo "=== 6b. Complaints: ${FEEDBACK_TOPIC} -> ${FEEDBACK_FUNCTION} ==="
# The topic. create-topic returns the existing one when it is there.
if aws sns get-topic-attributes --topic-arn "$FEEDBACK_TOPIC_ARN" --region "$REGION" >/dev/null 2>&1; then
  echo "Topic exists."
else
  act "create SNS topic ${FEEDBACK_TOPIC}" \
    aws sns create-topic --name "$FEEDBACK_TOPIC" --region "$REGION" --query 'TopicArn' --output text
fi
cat > "$TMP/feedback-topic-policy.json" <<EOF
{
  "Version": "2012-10-17",
  "Statement": [{
    "Sid": "OnlyOurMarketingConfigSetPublishes",
    "Effect": "Allow",
    "Principal": {"Service": "ses.amazonaws.com"},
    "Action": "sns:Publish",
    "Resource": "${FEEDBACK_TOPIC_ARN}",
    "Condition": {
      "StringEquals": {"AWS:SourceAccount": "${ACCOUNT_ID}"},
      "ArnLike": {"AWS:SourceArn": "${CONFIG_SET_ARN}"}
    }
  }]
}
EOF
act "let only ${CONFIG_SET} publish to ${FEEDBACK_TOPIC}" \
  aws sns set-topic-attributes --topic-arn "$FEEDBACK_TOPIC_ARN" --attribute-name Policy \
  --attribute-value "file://${TMP}/feedback-topic-policy.json" --region "$REGION"

# The role: read the email index and profiles, unsubscribe, cancel messages.
cat > "$TMP/feedback-permissions.json" <<EOF
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "FindAndUnsubscribeTheAccount",
      "Effect": "Allow",
      "Action": ["dynamodb:GetItem", "dynamodb:UpdateItem"],
      "Resource": "${USERS_TABLE_ARN}"
    },
    {
      "Sid": "CancelWhatWasScheduled",
      "Effect": "Allow",
      "Action": ["dynamodb:Query", "dynamodb:UpdateItem"],
      "Resource": "${TABLE_ARN}"
    }
  ]
}
EOF
FEEDBACK_ROLE_CREATED=false
if aws iam get-role --role-name "$FEEDBACK_ROLE" >/dev/null 2>&1; then
  echo "Role ${FEEDBACK_ROLE} exists."
else
  act "create role ${FEEDBACK_ROLE}" \
    aws iam create-role --role-name "$FEEDBACK_ROLE" --assume-role-policy-document "file://${TMP}/trust.json" \
    --description "Unsubscribes accounts that complained about promotional email" --query 'Role.Arn' --output text
  act "attach AWSLambdaBasicExecutionRole (CloudWatch Logs) to ${FEEDBACK_ROLE}" \
    aws iam attach-role-policy --role-name "$FEEDBACK_ROLE" \
    --policy-arn arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole
  FEEDBACK_ROLE_CREATED=true
fi
act "put inline policy ${FEEDBACK_POLICY} (users: get and update; marketing table: query and update)" \
  aws iam put-role-policy --role-name "$FEEDBACK_ROLE" --policy-name "$FEEDBACK_POLICY" \
  --policy-document "file://${TMP}/feedback-permissions.json"

echo "Building ./cmd/marketingfeedback (linux/amd64)..."
(cd "$BACKEND_DIR" && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o "${TMP}/feedback/bootstrap" ./cmd/marketingfeedback)
(cd "$TMP/feedback" && zip -q -j feedback.zip bootstrap)
FEEDBACK_ENV="{\"Variables\":{\"USERS_TABLE\":\"${USERS_TABLE}\",\"MARKETING_TABLE\":\"${TABLE}\",\"FEEDBACK_TOPIC_ARN\":\"${FEEDBACK_TOPIC_ARN}\"}}"
create_feedback_function() {
  if $FEEDBACK_ROLE_CREATED; then
    echo "Waiting for the new role to propagate..."
    sleep 12
  fi
  local attempt
  for attempt in 1 2 3 4; do
    if aws lambda create-function --function-name "$FEEDBACK_FUNCTION" --runtime provided.al2023 --handler bootstrap \
      --architectures x86_64 --role "$FEEDBACK_ROLE_ARN" --zip-file "fileb://${TMP}/feedback/feedback.zip" \
      --memory-size 128 --timeout 30 --description "Unsubscribes accounts that complained about promotional email" \
      --environment "$FEEDBACK_ENV" --region "$REGION" --query 'FunctionArn' --output text; then
      return 0
    fi
    echo "create-function failed (attempt ${attempt}); retrying in 10s..."
    sleep 10
  done
  return 1
}
update_feedback_function() {
  aws lambda update-function-code --function-name "$FEEDBACK_FUNCTION" \
    --zip-file "fileb://${TMP}/feedback/feedback.zip" --region "$REGION" --query 'LastModified' --output text
  aws lambda wait function-updated --function-name "$FEEDBACK_FUNCTION" --region "$REGION"
  aws lambda update-function-configuration --function-name "$FEEDBACK_FUNCTION" --role "$FEEDBACK_ROLE_ARN" \
    --timeout 30 --memory-size 128 --environment "$FEEDBACK_ENV" --region "$REGION" --query 'LastModified' --output text
  aws lambda wait function-updated --function-name "$FEEDBACK_FUNCTION" --region "$REGION"
}
if aws lambda get-function --function-name "$FEEDBACK_FUNCTION" --region "$REGION" >/dev/null 2>&1; then
  act "update code and configuration of ${FEEDBACK_FUNCTION}" update_feedback_function
else
  act "create function ${FEEDBACK_FUNCTION} (provided.al2023, 128 MB, 30 s)" create_feedback_function
fi
if aws lambda get-policy --function-name "$FEEDBACK_FUNCTION" --region "$REGION" --query 'Policy' --output text 2>/dev/null \
  | grep -q "\"${FEEDBACK_TOPIC_ARN}\""; then
  echo "SNS may already invoke ${FEEDBACK_FUNCTION}."
else
  act "let only ${FEEDBACK_TOPIC} invoke ${FEEDBACK_FUNCTION}" \
    aws lambda add-permission --function-name "$FEEDBACK_FUNCTION" --statement-id "${FEEDBACK_TOPIC}" \
    --action lambda:InvokeFunction --principal sns.amazonaws.com --source-arn "$FEEDBACK_TOPIC_ARN" \
    --region "$REGION" --output text --query 'Statement'
fi
# subscribe returns the existing subscription for the same endpoint.
act "subscribe ${FEEDBACK_FUNCTION} to ${FEEDBACK_TOPIC}" \
  aws sns subscribe --topic-arn "$FEEDBACK_TOPIC_ARN" --protocol lambda \
  --notification-endpoint "$FEEDBACK_FUNCTION_ARN" --region "$REGION" --query 'SubscriptionArn' --output text

cat > "$TMP/complaints-destination.json" <<EOF
{
  "Enabled": true,
  "MatchingEventTypes": ["COMPLAINT"],
  "SnsDestination": {"TopicArn": "${FEEDBACK_TOPIC_ARN}"}
}
EOF
HAS_COMPLAINTS=$(aws sesv2 get-configuration-set-event-destinations --configuration-set-name "$CONFIG_SET" --region "$REGION" \
  --query "EventDestinations[?Name=='${COMPLAINT_DESTINATION}'].Name | [0]" --output text 2>/dev/null || echo "None")
if [ "$HAS_COMPLAINTS" = "$COMPLAINT_DESTINATION" ]; then
  act "update event destination ${COMPLAINT_DESTINATION} (complaints to ${FEEDBACK_TOPIC})" \
    aws sesv2 update-configuration-set-event-destination --configuration-set-name "$CONFIG_SET" \
    --event-destination-name "$COMPLAINT_DESTINATION" --event-destination "file://${TMP}/complaints-destination.json" --region "$REGION"
else
  act "add event destination ${COMPLAINT_DESTINATION} (complaints to ${FEEDBACK_TOPIC})" \
    aws sesv2 create-configuration-set-event-destination --configuration-set-name "$CONFIG_SET" \
    --event-destination-name "$COMPLAINT_DESTINATION" --event-destination "file://${TMP}/complaints-destination.json" --region "$REGION"
fi

# ---------------------------------------------------------------------------
echo
echo "=== 7. API Lambda ${API_FUNCTION}: unsubscribe, welcome emails, release announcements ==="
cat > "$TMP/api-policy.json" <<EOF
{
  "Version": "2012-10-17",
  "Statement": [{
    "Sid": "ScheduleCancelAndAnnounce",
    "Effect": "Allow",
    "Action": ["dynamodb:GetItem", "dynamodb:PutItem", "dynamodb:Query", "dynamodb:UpdateItem"],
    "Resource": "${TABLE_ARN}"
  }]
}
EOF
act "put inline policy ${API_POLICY} on ${API_ROLE} (marketing table only: schedule the welcome emails, cancel a person's messages, keep release drafts)" \
  aws iam put-role-policy --role-name "$API_ROLE" --policy-name "$API_POLICY" \
  --policy-document "file://${TMP}/api-policy.json"

# update-function-configuration REPLACES the whole environment, and the API's
# holds secrets (JWT, OAuth). It is read into a private file, merged there with
# the two new values, and written back with --revision-id so that a change made
# in between makes the write fail instead of being overwritten. Nothing from it
# is printed but counts.
(umask 077 && aws lambda get-function-configuration --function-name "$API_FUNCTION" --region "$REGION" \
  --output json >"$TMP/api-config.json") || {
  echo "ERROR: could not read ${API_FUNCTION}. Run deploy/setup.sh first." >&2
  exit 1
}
set +e
ADMINS_ARG="__keep__"
if $ADMINS_GIVEN; then
  ADMINS_ARG="$NEW_ADMINS"
fi
(umask 077 && python3 - "$TMP/api-config.json" "$TMP/api-env.json" "$TABLE" "$KEY_FILE" "$WEBHOOK_FILE" \
  "$GITHUB_REPOSITORY" "$ADMINS_ARG" <<'PY'
import json, sys
cfg_path, out, table, key_file, hook_file, repo, admins = sys.argv[1:8]
cfg = json.load(open(cfg_path))
if cfg.get("LastUpdateStatus") == "InProgress":
    sys.stderr.write("the API function is still being updated; try again in a minute\n")
    sys.exit(4)
env = dict((cfg.get("Environment") or {}).get("Variables") or {})
want = {
    "MARKETING_TABLE": table,
    "UNSUBSCRIBE_SIGNING_KEY": open(key_file).read().strip(),
    "GITHUB_WEBHOOK_SECRET": open(hook_file).read().strip(),
    "GITHUB_REPOSITORY": repo,
}
if admins != "__keep__":
    want["ADMIN_USER_IDS"] = ",".join(a.strip() for a in admins.split(",") if a.strip())
count = len([a for a in (want.get("ADMIN_USER_IDS", env.get("ADMIN_USER_IDS", ""))).split(",") if a])
print("admins: %d user id(s)%s" % (count, "" if admins != "__keep__" else " (kept)"))
if all(env.get(k) == v for k, v in want.items()):
    print("already set; %d variable(s) in all" % len(env))
    sys.exit(3)
others = len([k for k in env if k not in want])
env.update(want)
json.dump({"Variables": env}, open(out, "w"))
print("will set %s, keeping %d other variable(s) as they were" % (", ".join(sorted(want)), others))
PY
)
API_RC=$?
set -e
if [ "$API_RC" -eq 3 ]; then
  echo "The promotional email settings are already set on ${API_FUNCTION}."
elif [ "$API_RC" -eq 0 ]; then
  write_api_env() {
    local rev
    rev=$(python3 -c "import json,sys; print(json.load(open(sys.argv[1]))['RevisionId'])" "$TMP/api-config.json")
    aws lambda update-function-configuration --function-name "$API_FUNCTION" --region "$REGION" \
      --revision-id "$rev" --environment "file://${TMP}/api-env.json" --query 'LastModified' --output text
    aws lambda wait function-updated --function-name "$API_FUNCTION" --region "$REGION"
  }
  act "update the promotional email settings of ${API_FUNCTION} (the other variables are written back as they were)" write_api_env
else
  exit 1
fi

# ---------------------------------------------------------------------------
if $APPLY; then
  echo
  echo "=== 8. Smoke test: one run, which reports its mode ==="
  aws lambda invoke --function-name "$FUNCTION" --payload '{}' --cli-binary-format raw-in-base64-out \
    --region "$REGION" "${TMP}/smoke.json" >/dev/null
  if grep -q "\"mode\":\"${MODE_VALUE}\"" "${TMP}/smoke.json"; then
    echo "OK: the worker runs in mode ${MODE_VALUE}: $(cat "${TMP}/smoke.json")"
  else
    echo "WARNING: unexpected smoke test response:" >&2
    cat "${TMP}/smoke.json" >&2
    exit 1
  fi
fi

echo
if $APPLY; then
  echo "Done. Sending mode: ${MODE_VALUE}."
else
  echo "Dry run complete. Re-run with --apply to make these changes."
fi
cat <<EOF
Before any real promotional email:
  0. Deploy the API code with POST /unsubscribe and /settings/marketing, and the
     frontend with the /unsubscribe page and the Settings switch.
  1. Sign up with a test address and the box ticked: five welcome emails are
     scheduled (see the indifferent-fun-marketing table).
  2. Test with --mode allowlist --test-recipients <your addresses>, from an
     account that opted in and confirmed its address, and check the email in
     Gmail (SPF, DKIM and DMARC pass, the unsubscribe link works).
  3. Only then --mode live --confirm-live.

Release announcements (once the API code is deployed, and with your approval,
since this changes the GitHub repository's settings):
  1. GitHub > Settings > Webhooks > Add webhook, on ${GITHUB_REPOSITORY}:
       Payload URL   ${WEBHOOK_URL}
       Content type  application/json
       Secret        the value of ${WEBHOOK_PARAM}:
                     aws ssm get-parameter --name ${WEBHOOK_PARAM} --with-decryption \
                       --query Parameter.Value --output text --region ${REGION}
       Events        "Let me select individual events" > Releases only
  2. GitHub sends a ping; the API answers 200. Publish a release: a draft appears
     at https://${DOMAIN}/admin/announcements for the admins (--admin-user-ids).
  3. Nothing is emailed until an admin approves and sends it, in live mode.
EOF
