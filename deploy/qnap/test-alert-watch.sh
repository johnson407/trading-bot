#!/bin/sh
set -u

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
SCRIPT="$ROOT/deploy/qnap/alert-watch.sh"
FIXTURE="$ROOT/deploy/qnap/fixtures/alert-mail.log"
TMP=$(mktemp -d "${TMPDIR:-/tmp}/alert-watch-test.XXXXXX")
trap 'rm -rf "$TMP"' EXIT HUP INT TERM

PASS=0
FAIL=0
CASE=""

pass() {
    PASS=$((PASS + 1))
    printf 'PASS %s\n' "$1"
}

fail() {
    FAIL=$((FAIL + 1))
    printf 'FAIL %s\n' "$1"
}

check() {
    description=$1
    shift
    if "$@"; then
        pass "$description"
    else
        fail "$description"
    fi
}

assert_eq() {
    [ "$1" = "$2" ]
}

assert_file_contains() {
    [ -f "$1" ] && grep -Fq -- "$2" "$1"
}

assert_file_absent() {
    [ ! -e "$1" ]
}

assert_file_not_contains() {
    [ ! -f "$1" ] || ! grep -Fq -- "$2" "$1"
}

mkdir -p "$TMP/bin"
cat > "$TMP/bin/docker" <<'STUB'
#!/bin/sh
printf 'docker %s\n' "$*" >> "${STUB_LOG:-/dev/null}"
cmd=${1:-}
shift || true

case "$cmd" in
    compose)
        while [ $# -gt 0 ]; do
            case "$1" in
                -f)
                    shift 2
                    ;;
                exec)
                    shift
                    break
                    ;;
                *)
                    shift
                    ;;
            esac
        done
        cmdstr=""
        for arg in "$@"; do
            cmdstr=$arg
        done
        case "$cmdstr" in
            *'stat -c'*)
                if [ "${STUB_STAT_FAIL:-0}" = "1" ]; then
                    exit 1
                fi
                ;;
            *'tail -c'*)
                if [ "${STUB_READ_FAIL:-0}" = "1" ]; then
                    exit 1
                fi
                if [ "${STUB_READ_SHORT:-0}" = "1" ]; then
                    printf 'short'
                    exit 0
                fi
                ;;
        esac
        cd "$STUB_APP_DIR" || exit 1
        exec sh -c "$cmdstr"
        ;;
esac

exit 0
STUB
chmod +x "$TMP/bin/docker"

if [ ! -f "$FIXTURE" ]; then
    fail "tracked alert mail fixture exists"
    printf '\n%d passed, %d failed\n' "$PASS" "$FAIL"
    exit 1
fi

verified_email() {
    cat <<'MAIL'
[2026-12-23 09:00:00] production.DEBUG: From: Grid Trading Bot <hello@example.com>
To: johnson407@gmail.com
Subject: Verify Email Address
MIME-Version: 1.0
Content-Type: text/html; charset=utf-8

<!DOCTYPE html>
<html>
    <body>
        <p>Verify your email address.</p>
    </body>
</html>
MAIL
}

new_case() {
    CASE=$(mktemp -d "$TMP/case.XXXXXX")
    cp "$SCRIPT" "$CASE/alert-watch.sh"
    chmod +x "$CASE/alert-watch.sh"
    : > "$CASE/docker-compose.prod.yml"
    mkdir -p "$CASE/state" "$CASE/app/storage/logs"
    : > "$CASE/app/storage/logs/laravel.log"
}

run_watch() {
    (
        cd "$CASE" || exit 1
        export PATH="$TMP/bin:$PATH"
        export STATE_DIR="$CASE/state"
        export OUT="$CASE/alerts.log"
        export COMPOSE_FILE="$CASE/docker-compose.prod.yml"
        export STUB_APP_DIR="$CASE/app"
        export STUB_LOG="$CASE/docker.log"
        "$CASE/alert-watch.sh" "$@"
    )
}

app_log() {
    printf '%s\n' "$CASE/app/storage/logs/laravel.log"
}

state_file() {
    printf '%s\n' "$CASE/state/.alert-watch-state"
}

heartbeat_file() {
    printf '%s\n' "$CASE/state/.alert-watch-heartbeat"
}

# Missing script fails before any implementation exists.
new_case
run_watch
check "watcher runs and creates state" test -s "$(state_file)"
check "watcher records heartbeat" test -s "$(heartbeat_file)"

# First run baselines at EOF and does not replay historical alerts.
new_case
cp "$FIXTURE" "$(app_log)"
run_watch
check "first run succeeds" test "$?" -eq 0
check "first run writes state" test -s "$(state_file)"
check "first run writes heartbeat" test -s "$(heartbeat_file)"
check "first run does not replay alerts" test ! -s "$CASE/alerts.log"

# A new critical alert is appended with the existing format.
cat "$FIXTURE" >> "$(app_log)"
run_watch
check "critical alert appended" assert_file_contains "$CASE/alerts.log" "ALERT_MAIL Subject: Engine heartbeat missing"
check "alert line has UTC timestamp prefix" sh -c "grep -Eq '^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z ALERT_MAIL Subject: Engine heartbeat missing\$' '$CASE/alerts.log'"
check "alert appended once" sh -c "[ \$(wc -l < '$CASE/alerts.log') -eq 1 ]"
check "new alerts log uses operator-readable mode" assert_eq "$(stat -c %a "$CASE/alerts.log")" "640"
check "compose file flag recorded" assert_file_contains "$CASE/docker.log" "-f $CASE/docker-compose.prod.yml exec -T app"

# Non-critical mail is ignored.
new_case
: > "$(app_log)"
run_watch
verified_email >> "$(app_log)"
run_watch
check "non-critical mail does not append" test ! -s "$CASE/alerts.log"

# Failed read leaves state and heartbeat untouched, then catches up.
new_case
run_watch
offset_before=$(cat "$(state_file)")
hb_before=$(cat "$(heartbeat_file)")
cat "$FIXTURE" >> "$(app_log)"
if STUB_READ_FAIL=1 run_watch; then rc=0; else rc=$?; fi
check "failed read exits non-zero" test "$rc" -ne 0
check "failed read does not append" test ! -s "$CASE/alerts.log"
check "failed read leaves state unchanged" assert_eq "$(cat "$(state_file)")" "$offset_before"
check "failed read leaves heartbeat unchanged" assert_eq "$(cat "$(heartbeat_file)")" "$hb_before"
run_watch
check "catch-up appends alert after read recovers" assert_file_contains "$CASE/alerts.log" "ALERT_MAIL Subject: Engine heartbeat missing"

# A short read is treated as a failed read.
new_case
run_watch
offset_before=$(cat "$(state_file)")
cat "$FIXTURE" >> "$(app_log)"
if STUB_READ_SHORT=1 run_watch; then rc=0; else rc=$?; fi
check "short read exits non-zero" test "$rc" -ne 0
check "short read does not append" test ! -s "$CASE/alerts.log"
check "short read leaves state unchanged" assert_eq "$(cat "$(state_file)")" "$offset_before"
run_watch
check "short read retries successfully" assert_file_contains "$CASE/alerts.log" "ALERT_MAIL Subject: Engine heartbeat missing"

# Stat failure with existing state leaves state and heartbeat unchanged.
new_case
run_watch
cat "$FIXTURE" >> "$(app_log)"
offset_before=$(cat "$(state_file)")
hb_before=$(cat "$(heartbeat_file)")
if STUB_STAT_FAIL=1 run_watch; then rc=0; else rc=$?; fi
check "existing-state stat failure exits non-zero" test "$rc" -ne 0
check "existing-state stat failure does not append" test ! -s "$CASE/alerts.log"
check "existing-state stat failure leaves state unchanged" assert_eq "$(cat "$(state_file)")" "$offset_before"
check "existing-state stat failure leaves heartbeat unchanged" assert_eq "$(cat "$(heartbeat_file)")" "$hb_before"
run_watch
check "existing-state stat failure catches up later" assert_file_contains "$CASE/alerts.log" "ALERT_MAIL Subject: Engine heartbeat missing"

# A corrupt state file is a hard error, not a silent re-baseline.
new_case
run_watch
cat "$FIXTURE" >> "$(app_log)"
hb_before=$(cat "$(heartbeat_file)")
printf 'corrupt\n' > "$(state_file)"
if run_watch; then rc=0; else rc=$?; fi
check "corrupt state exits non-zero" test "$rc" -ne 0
check "corrupt state does not append" test ! -s "$CASE/alerts.log"
check "corrupt state is left untouched" assert_eq "$(cat "$(state_file)")" "corrupt"
check "corrupt state leaves heartbeat unchanged" assert_eq "$(cat "$(heartbeat_file)")" "$hb_before"
rm -f "$(state_file)"
run_watch
check "explicit state removal re-baselines" test -s "$(state_file)"

# A partially written critical email is held until completed, then emitted once.
new_case
run_watch
mail_lines=$(wc -l < "$FIXTURE" | tr -d ' ')
head -n $((mail_lines - 1)) "$FIXTURE" >> "$(app_log)"
run_watch
check "partial critical mail run succeeds" test "$?" -eq 0
check "partial critical mail not appended" test ! -s "$CASE/alerts.log"
tail -n 1 "$FIXTURE" >> "$(app_log)"
run_watch
check "completed critical mail appended once" sh -c "[ \$(wc -l < '$CASE/alerts.log') -eq 1 ] && grep -Fq 'ALERT_MAIL Subject: Engine heartbeat missing' '$CASE/alerts.log'"
run_watch
check "completed critical mail is not duplicated" sh -c "[ \$(wc -l < '$CASE/alerts.log') -eq 1 ]"

# A snapshot that ends in the middle of a line is held until the line completes.
new_case
run_watch
total=$(wc -c < "$FIXTURE" | tr -d ' ')
half=$((total / 2))
head -c "$half" "$FIXTURE" >> "$(app_log)"
run_watch
check "mid-line partial mail run succeeds" test "$?" -eq 0
check "mid-line partial mail not appended" test ! -s "$CASE/alerts.log"
tail -c +$((half + 1)) "$FIXTURE" >> "$(app_log)"
run_watch
check "mid-line completed mail appended once" sh -c "[ \$(wc -l < '$CASE/alerts.log') -eq 1 ] && grep -Fq 'ALERT_MAIL Subject: Engine heartbeat missing' '$CASE/alerts.log'"

# A failed baseline writes no state; a later healthy run baselines.
new_case
if STUB_STAT_FAIL=1 run_watch; then rc=0; else rc=$?; fi
check "failed baseline exits non-zero" test "$rc" -ne 0
check "failed baseline writes no state" assert_file_absent "$(state_file)"
check "failed baseline writes no heartbeat" assert_file_absent "$(heartbeat_file)"
run_watch
check "later baseline writes state" test -s "$(state_file)"

# Truncation/reset and inode replacement reset the position.
new_case
run_watch
cat "$FIXTURE" >> "$(app_log)"
run_watch
check "first alert emitted before rotation" assert_file_contains "$CASE/alerts.log" "ALERT_MAIL Subject: Engine heartbeat missing"
: > "$(app_log)"
cp "$FIXTURE" "$CASE/new.log"
mv "$CASE/new.log" "$(app_log)"
run_watch
check "new inode alert emitted after reset" sh -c "[ \$(wc -l < '$CASE/alerts.log') -eq 2 ]"
: > "$(app_log)"
run_watch
cat "$FIXTURE" >> "$(app_log)"
run_watch
check "truncated same-inode alert emitted after reset" sh -c "[ \$(wc -l < '$CASE/alerts.log') -eq 3 ]"

# Lock contention skips the overlapping run; a stale lock is recovered.
new_case
run_watch
cat "$FIXTURE" >> "$(app_log)"
: > "$CASE/docker.log"
mkdir -p "$CASE/state/.alert-watch.lock"
printf '%s\n' "$$" > "$CASE/state/.alert-watch.lock/pid"
run_watch
check "live lock skips run without appending" test ! -s "$CASE/alerts.log"
check "live lock is preserved" test -d "$CASE/state/.alert-watch.lock"
check "live lock avoids reading app log" test ! -s "$CASE/docker.log"
rm -rf "$CASE/state/.alert-watch.lock"
mkdir -p "$CASE/state/.alert-watch.lock"
printf '%s\n' "999999" > "$CASE/state/.alert-watch.lock/pid"
run_watch
check "stale lock is recovered and alert appended" assert_file_contains "$CASE/alerts.log" "ALERT_MAIL Subject: Engine heartbeat missing"
check "stale lock is removed after run" assert_file_absent "$CASE/state/.alert-watch.lock"

# Health check reports missing, stale, and fresh heartbeats.
new_case
if run_watch --check; then rc=0; else rc=$?; fi
check "missing heartbeat is unhealthy" test "$rc" -ne 0
printf '0\n' > "$(heartbeat_file)"
if run_watch --check; then rc=0; else rc=$?; fi
check "stale heartbeat is unhealthy" test "$rc" -ne 0
printf 'not-a-timestamp\n' > "$(heartbeat_file)"
if run_watch --check; then rc=0; else rc=$?; fi
check "invalid heartbeat is unhealthy" test "$rc" -ne 0
now=$(date +%s)
printf '%s\n' "$now" > "$(heartbeat_file)"
check "fresh heartbeat is healthy" run_watch --check

# The watcher still runs when PATH contains only the stub docker directory.
new_case
cat "$FIXTURE" >> "$(app_log)"
(
    cd "$CASE" || exit 1
    env PATH="$TMP/bin" STATE_DIR="$CASE/state" OUT="$CASE/alerts.log" \
        COMPOSE_FILE="$CASE/docker-compose.prod.yml" STUB_APP_DIR="$CASE/app" \
        STUB_LOG="$CASE/docker.log" "$CASE/alert-watch.sh"
)
rc=$?
check "stub-only PATH run succeeds" test "$rc" -eq 0
cat "$FIXTURE" >> "$(app_log)"
(
    cd "$CASE" || exit 1
    env PATH="$TMP/bin" STATE_DIR="$CASE/state" OUT="$CASE/alerts.log" \
        COMPOSE_FILE="$CASE/docker-compose.prod.yml" STUB_APP_DIR="$CASE/app" \
        STUB_LOG="$CASE/docker.log" "$CASE/alert-watch.sh"
)
check "stub-only PATH appends critical alert" assert_file_contains "$CASE/alerts.log" "ALERT_MAIL Subject: Engine heartbeat missing"

printf '\n%d passed, %d failed\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
