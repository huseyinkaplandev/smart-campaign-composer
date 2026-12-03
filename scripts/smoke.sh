#!/bin/sh
# Walks one campaign through the API in mock mode and compares every answer
# with the API contract: create, segment, content, approve and get until
# delivery ends. Exact keys and types; an extra or missing field fails. Never
# calls the real model: it stops when the server is not in mock mode. Needs curl
# and jq. POSIX sh.
set -eu

base="${SMOKE_BASE_URL:-http://localhost:${API_PORT:-8080}}"
brief="İstanbul'da son 30 günde sepete ürün ekleyip alışveriş yapmayan kullanıcılara kampanya gönder."
work="$(mktemp -d)"
trap 'rm -f "$work/body"; rmdir "$work"' EXIT

fail() {
  echo "smoke: $1" >&2
  [ ! -s "$work/body" ] || { cat "$work/body" >&2; echo >&2; }
  exit 1
}

# call <step> <wanted status> <method> <path> [curl arguments]
call() {
  step="$1" wanted="$2" method="$3" path="$4"
  shift 4
  status="$(curl -sS --max-time 70 -o "$work/body" -w '%{http_code}' -X "$method" "$@" "$base$path")" ||
    fail "$step: no answer from $base$path"
  [ "$status" = "$wanted" ] || fail "$step: status $status, want $wanted"
}

# check <step> <jq condition>
check() {
  jq -e --argjson id "${id:-0}" --arg brief "$brief" "
    def keys_are(\$names): type == \"object\" and (keys == (\$names | sort));
    def count: type == \"number\" and . >= 0 and floor == .;
    def text: type == \"string\" and length > 0;
    def criteria: type == \"array\" and all(.[]; type == \"string\");
    def audience:
      (.rule | type == \"object\") and (.unsupported_criteria | criteria)
      and (.matched | count) and (.sms_eligible | count) and (.email_eligible | count)
      and .sms_eligible <= .matched and .email_eligible <= .matched;
    def sms: keys_are([\"body\"]) and (.body | text);
    def email: keys_are([\"subject\", \"preheader\", \"body\"])
      and (.subject | text) and (.preheader | text) and (.body | text);
    def no_audience: .rule == null and .unsupported_criteria == []
      and .matched == null and .sms_eligible == null and .email_eligible == null;
    def detail: keys_are([\"id\", \"brief\", \"status\", \"rule\", \"unsupported_criteria\", \"matched\",
      \"sms_eligible\", \"email_eligible\", \"content\", \"delivery\"])
      and .id == \$id and .brief == \$brief;
    def not_approved: detail and .delivery == null;
    def counts: keys_are([\"total\", \"queued\", \"sent\", \"failed\"]) and all(.[]; count)
      and .total == .queued + .sent + .failed;
    def approved: detail and audience and (.content | type == \"object\")
      and (.delivery | keys_are([\"sms\", \"email\"]) and (.sms | counts) and (.email | counts))
      and .delivery.sms.total == .sms_eligible and .delivery.email.total == .email_eligible;
    $2
  " "$work/body" >/dev/null || fail "$1: the answer does not match the contract"
  echo "smoke: $1 ok"
}

# check_error <step> <code>: the body holds only the error code.
check_error() {
  check "$1" "keys_are([\"error\"]) and .error == \"$2\""
}

tries=0
until curl -fsS --max-time 2 -o /dev/null "$base/readyz" 2>/dev/null; do
  tries=$((tries + 1))
  [ "$tries" -lt 60 ] || fail "$base/readyz is not ready"
  sleep 1
done

# Only mock mode reads the header, before it looks for the campaign; the real
# mode answers 404 here and no model is called either way.
call 'mock mode' 400 POST /api/campaigns/0/content -H 'X-LLM-Mock-Scenario: no_such_scenario'
check_error 'mock mode' unknown_mock_scenario

call 'mode' 200 GET /api/mode
check 'mode' 'keys_are(["llm_mode"]) and .llm_mode == "mock"'

call 'create' 201 POST /api/campaigns -H 'Content-Type: application/json' \
  --data-binary "$(jq -cn --arg brief "$brief" '{brief: $brief}')"
check 'create' 'keys_are(["id", "status"]) and (.id | count) and .status == "draft"'
id="$(jq -r .id "$work/body")"
campaign="/api/campaigns/$id"
valid='X-LLM-Mock-Scenario: valid'

call 'get draft' 200 GET "$campaign"
check 'get draft' 'not_approved and .status == "draft" and no_audience and .content == null'

call 'recent campaigns' 200 GET /api/campaigns/recent
check 'recent campaigns' 'keys_are(["campaigns"]) and (.campaigns[0]
  | keys_are(["id", "brief_start", "status", "created_at", "delivery"])
  and .id == $id and .status == "draft" and (.brief_start | text) and (.created_at | text) and .delivery == null)'

call 'content without an audience' 409 POST "$campaign/content" -H "$valid"
check_error 'content without an audience' campaign_status_conflict

call 'segment' 200 POST "$campaign/segment" -H "$valid"
check 'segment' 'keys_are(["campaign_id", "status", "rule", "unsupported_criteria", "matched", "sms_eligible", "email_eligible"])
  and .campaign_id == $id and .status == "audience_ready" and audience'

call 'get audience_ready' 200 GET "$campaign"
check 'get audience_ready' 'not_approved and .status == "audience_ready" and audience and .content == null'

call 'invalid content' 422 POST "$campaign/content" -H 'X-LLM-Mock-Scenario: invented_link'
check 'invalid content' 'keys_are(["error", "errors"]) and .error == "content_invalid" and (.errors | length > 0)
  and all(.errors[]; keys_are(["path", "code", "message"]) and all(.[]; text))'

call 'get after invalid content' 200 GET "$campaign"
check 'get after invalid content' 'not_approved and .status == "audience_ready" and audience and .content == null'

call 'content' 200 POST "$campaign/content" -H "$valid"
check 'content' 'keys_are(["campaign_id", "status", "sms", "email"])
  and .campaign_id == $id and .status == "content_ready" and (.sms | sms) and (.email | email)'

call 'get content_ready' 200 GET "$campaign"
check 'get content_ready' 'not_approved and .status == "content_ready" and audience
  and (.content | keys_are(["sms", "email"]) and (.sms | sms) and (.email | email))'

call 'get unknown campaign' 404 GET /api/campaigns/0
check_error 'get unknown campaign' campaign_not_found

call 'approve' 202 POST "$campaign/approve"
check 'approve' 'keys_are(["campaign_id", "status"]) and .campaign_id == $id and .status == "sending"'

call 'second approve' 409 POST "$campaign/approve"
check_error 'second approve' campaign_status_conflict

call 'approve unknown campaign' 404 POST /api/campaigns/0/approve
check_error 'approve unknown campaign' campaign_not_found

tries=0
while :; do
  call 'get delivery' 200 GET "$campaign"
  [ "$(jq -r .status "$work/body")" = sending ] || break
  check 'get sending' 'approved'
  tries=$((tries + 1))
  [ "$tries" -lt 90 ] || fail 'the campaign is still sending'
  sleep 2
done
check 'get completed' 'approved and .status == "completed"
  and .delivery.sms.queued == 0 and .delivery.email.queued == 0
  and .delivery.sms.sent + .delivery.email.sent > 0'

echo "smoke: campaign $id went from create to completed: $(jq -c .delivery "$work/body")"
