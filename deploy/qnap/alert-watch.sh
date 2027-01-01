#!/bin/sh
set -eu

# Cron and minimal shells may omit standard utility directories.
PATH="${PATH:-/usr/bin:/bin}:/usr/local/bin:/usr/bin:/bin"

# QNAP Container Station keeps Docker outside the non-interactive PATH.
if ! command -v docker >/dev/null 2>&1; then
    for docker_dir in /share/CACHEDEV2_DATA/.qpkg/container-station/bin /usr/local/bin /usr/bin; do
        if [ -x "$docker_dir/docker" ]; then
            PATH="$docker_dir:$PATH"
            break
        fi
    done
fi
export PATH
LC_ALL=C
export LC_ALL
umask 077

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
cd "$SCRIPT_DIR"

COMPOSE_FILE=${COMPOSE_FILE:-$SCRIPT_DIR/docker-compose.prod.yml}
STATE_DIR=${STATE_DIR:-$SCRIPT_DIR}
OUT=${OUT:-/share/Docker/trading-bot-alerts.log}
CHECK_MAX_AGE=${ALERT_WATCH_MAX_AGE:-180}

STATE_FILE="$STATE_DIR/.alert-watch-state"
HEARTBEAT_FILE="$STATE_DIR/.alert-watch-heartbeat"
LOCK_DIR="$STATE_DIR/.alert-watch.lock"
TMP_CHUNK=""
TMP_ALERTS=""
TMP_META=""
LOCK_OWNED=0

usage() {
    cat <<'EOF'
Usage: ./alert-watch.sh [--check]

With no argument, read new entries from the application log, append critical
AlertMail lines to the alerts log, and record a successful-run heartbeat.

  --check    Exit non-zero when no successful run is recent.
EOF
}

cleanup() {
    [ -n "${TMP_CHUNK:-}" ] && rm -f "$TMP_CHUNK"
    [ -n "${TMP_ALERTS:-}" ] && rm -f "$TMP_ALERTS"
    [ -n "${TMP_META:-}" ] && rm -f "$TMP_META"
    if [ "${LOCK_OWNED:-0}" = "1" ]; then
        rm -rf "$LOCK_DIR"
    fi
}

trap cleanup EXIT HUP INT TERM

acquire_lock() {
    if mkdir "$LOCK_DIR" 2>/dev/null; then
        LOCK_OWNED=1
        printf '%s\n' "$$" > "$LOCK_DIR/pid"
        return 0
    fi

    lock_pid=$(cat "$LOCK_DIR/pid" 2>/dev/null || true)
    attempts=0
    while [ -z "$lock_pid" ] && [ "$attempts" -lt 5 ]; do
        sleep 0.1
        lock_pid=$(cat "$LOCK_DIR/pid" 2>/dev/null || true)
        attempts=$((attempts + 1))
    done
    if [ -n "$lock_pid" ] && kill -0 "$lock_pid" 2>/dev/null; then
        return 1
    fi

    rm -rf "$LOCK_DIR"
    if mkdir "$LOCK_DIR" 2>/dev/null; then
        LOCK_OWNED=1
        printf '%s\n' "$$" > "$LOCK_DIR/pid"
        return 0
    fi
    return 1
}

check_health() {
    if [ ! -s "$HEARTBEAT_FILE" ]; then
        printf 'alert-watch: unhealthy: no heartbeat at %s\n' "$HEARTBEAT_FILE" >&2
        return 1
    fi

    last=$(sed -n '1p' "$HEARTBEAT_FILE" | tr -d '\r')
    case "$last" in
        ''|*[!0-9]*)
            printf 'alert-watch: unhealthy: invalid heartbeat at %s\n' "$HEARTBEAT_FILE" >&2
            return 1
            ;;
    esac

    now=$(date +%s)
    age=$((now - last))
    if [ "$age" -lt 0 ]; then
        age=0
    fi

    if [ "$age" -le "$CHECK_MAX_AGE" ]; then
        printf 'alert-watch: healthy: last successful run %ss ago\n' "$age"
        return 0
    fi

    printf 'alert-watch: unhealthy: last successful run %ss ago (threshold %ss)\n' \
        "$age" "$CHECK_MAX_AGE" >&2
    return 1
}

compose_exec() {
    docker compose -f "$COMPOSE_FILE" exec -T app sh -c "$1"
}

read_snapshot() {
    snapshot=$(compose_exec 'stat -c "%i %s" storage/logs/laravel.log' 2>/dev/null) || return 1
    inode=$(printf '%s\n' "$snapshot" | awk 'NR == 1 { print $1 }')
    size=$(printf '%s\n' "$snapshot" | awk 'NR == 1 { print $2 }')
    case "$inode" in
        ''|*[!0-9]*) return 1 ;;
    esac
    case "$size" in
        ''|*[!0-9]*) return 1 ;;
    esac
    return 0
}

write_state() {
    tmp="$STATE_FILE.tmp.$$"
    printf '%s\n%s\n' "$1" "$2" > "$tmp"
    mv "$tmp" "$STATE_FILE"
}

write_heartbeat() {
    tmp="$HEARTBEAT_FILE.tmp.$$"
    date +%s > "$tmp"
    mv "$tmp" "$HEARTBEAT_FILE"
}

parse_chunk() {
    chunk_file=$1
    total=$2
    alerts_file="$STATE_DIR/.alert-watch-alerts.$$"
    meta_file="$STATE_DIR/.alert-watch-meta.$$"
    TMP_ALERTS="$alerts_file"
    TMP_META="$meta_file"

    if ! LC_ALL=C awk -v total="$total" -v meta="$meta_file" '
        BEGIN {
            consumed = 0
            pos = 0
            inmail = 0
            crit = 0
            subj = ""
            mail_start = 0
        }
        function flush() {
            if (inmail && crit) print "ALERT_MAIL " subj
            inmail = 0
        }
        {
            pos_before = pos
            line_len = length($0)
            if (pos + line_len < total) {
                has_nl = 1
                next_pos = pos + line_len + 1
            } else {
                has_nl = 0
                next_pos = pos + line_len
            }
            if (!has_nl) {
                next
            }

            line = $0
            if (line ~ /^\[[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9] /) {
                if (inmail) {
                    flush()
                    consumed = pos_before
                }
                if (line ~ /production\.DEBUG: From:/) {
                    inmail = 1
                    subj = ""
                    crit = 0
                    mail_start = pos_before
                } else {
                    inmail = 0
                    consumed = next_pos
                }
            } else if (inmail) {
                if (line ~ /^Subject: /) subj = line
                if (line ~ /critical alert/) crit = 1
                if (line ~ /<\/html>/) {
                    flush()
                    consumed = next_pos
                }
            } else {
                consumed = next_pos
            }
            pos = next_pos
        }
        END {
            if (inmail && consumed > mail_start) consumed = mail_start
            if (consumed < 0) consumed = 0
            print consumed > meta
            close(meta)
        }
    ' "$chunk_file" > "$alerts_file"; then
        return 1
    fi

    consumed=$(sed -n '1p' "$meta_file" | tr -d '\r')
    case "$consumed" in
        ''|*[!0-9]*) return 1 ;;
    esac
}

run_once() {
    if ! read_snapshot; then
        printf 'alert-watch: failed to stat application log\n' >&2
        return 1
    fi

    if [ ! -f "$STATE_FILE" ]; then
        write_state "$inode" "$size"
        write_heartbeat
        return 0
    fi

    state_inode=$(sed -n '1p' "$STATE_FILE" | tr -d '\r')
    state_offset=$(sed -n '2p' "$STATE_FILE" | tr -d '\r')
    case "$state_inode" in
        ''|*[!0-9]*) state_inode="" ;;
    esac
    case "$state_offset" in
        ''|*[!0-9]*) state_offset="" ;;
    esac

    if [ -z "$state_inode" ] || [ -z "$state_offset" ]; then
        printf 'alert-watch: invalid state file %s; remove it explicitly to re-baseline\n' \
            "$STATE_FILE" >&2
        return 1
    fi

    start=$state_offset
    if [ "$inode" != "$state_inode" ] || [ "$size" -lt "$start" ]; then
        start=0
    fi

    if [ "$size" -eq "$start" ]; then
        write_state "$inode" "$start"
        write_heartbeat
        return 0
    fi

    bytes=$((size - start))
    chunk_file="$STATE_DIR/.alert-watch-chunk.$$"
    TMP_CHUNK="$chunk_file"
    if ! compose_exec "tail -c +$((start + 1)) storage/logs/laravel.log | head -c $bytes" > "$chunk_file" 2>/dev/null; then
        printf 'alert-watch: failed to read application log\n' >&2
        return 1
    fi

    actual=$(wc -c < "$chunk_file" | tr -d ' ')
    if [ "$actual" != "$bytes" ]; then
        printf 'alert-watch: incomplete read (%s of %s bytes)\n' "$actual" "$bytes" >&2
        return 1
    fi

    if ! parse_chunk "$chunk_file" "$actual"; then
        printf 'alert-watch: failed to parse application log\n' >&2
        return 1
    fi

    if [ "$consumed" -gt "$bytes" ]; then
        printf 'alert-watch: parser returned an invalid position\n' >&2
        return 1
    fi

    if [ -s "$TMP_ALERTS" ]; then
        while IFS= read -r line; do
            if [ ! -e "$OUT" ]; then
                (umask 027; : >> "$OUT")
            fi
            printf '%s %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$line" >> "$OUT"
        done < "$TMP_ALERTS"
    fi

    new_offset=$((start + consumed))
    write_state "$inode" "$new_offset"
    write_heartbeat
    return 0
}

case "${1:-}" in
    --check)
        if check_health; then
            exit 0
        fi
        exit 1
        ;;
    -h|--help)
        usage
        exit 0
        ;;
    '')
        ;;
    *)
        usage >&2
        exit 1
        ;;
esac

mkdir -p "$STATE_DIR"
if ! acquire_lock; then
    exit 0
fi
if ! run_once; then
    exit 1
fi
exit 0
