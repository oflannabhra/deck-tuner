#!/usr/bin/env bash
# Play every chunk of a run directory with GNU parallel (plans/2026-12-13-phase-4-workers.md step 3).
#
#   run.sh RUN_DIR [--slots LIST] [--detach]
#
# Runs on the coordinator (forge-1). Each chunk is one run-chunk.sh call on
# a slot; the run directory has the same path on every worker (the share),
# so nothing is transferred. Slots: --slots, else SLOTS in run.env, else
# 4/:,4/forge-2,4/forge-3 (`4/:` alone for the Mac). parallel's joblog
# makes a rerun of the same command resume: finished chunks are skipped,
# failed ones retried. --detach starts the same command under
# `systemd-run --user --unit deck-tuner-<experiment>` when the user lingers,
# else `setsid nohup` (pid in RUN_DIR/run.pid), so
# it outlives the SSH session. Ends with status.sh and, once every chunk
# is done, reduce.sh (only when results changed since the last reduce).
#
# The first run records which tools directory it used in RUN_DIR/bin.path;
# later runs from another directory are refused (one build per experiment).
set -uo pipefail

usage() { echo "usage: run.sh RUN_DIR [--slots LIST] [--detach]" >&2; exit 2; }
[ $# -ge 1 ] || usage
run_arg=$1; shift
slots="" detach=0
while [ $# -gt 0 ]; do
	case $1 in
	--slots) [ $# -ge 2 ] || usage; slots=$2; shift 2 ;;
	--detach) detach=1; shift ;;
	*) usage ;;
	esac
done
here=$(cd "$(dirname "$0")" && pwd -P)
run=$(cd "$run_arg" && pwd -P) || exit 2
[ -d "$run/chunks" ] && [ -f "$run/run.env" ] || { echo "run: $run is not a staged run directory" >&2; exit 2; }
exp=$(sed -n 's/^EXPERIMENT=//p' "$run/run.env")
[ -n "$slots" ] || slots=$(sed -n 's/^SLOTS=//p' "$run/run.env")
[ -n "$slots" ] || slots=4/:,4/forge-2,4/forge-3

if [ -f "$run/bin.path" ]; then
	pinned=$(cat "$run/bin.path")
	[ "$pinned" = "$here" ] || { echo "run: $exp was started with $pinned/run.sh; use that one" >&2; exit 2; }
else
	echo "$here" > "$run/bin.path"
fi

if [ $detach -eq 1 ]; then
	# A user unit outlives the SSH session only when the user lingers.
	if command -v systemd-run >/dev/null 2>&1 &&
		[ "$(loginctl show-user "$(id -un)" -p Linger --value 2>/dev/null)" = yes ]; then
		systemd-run --user --unit "deck-tuner-$exp" --collect "$here/run.sh" "$run" --slots "$slots" || exit 1
		echo "started unit deck-tuner-$exp; follow: journalctl --user -fu deck-tuner-$exp; stop: systemctl --user stop deck-tuner-$exp"
	else
		if [ -f "$run/run.pid" ] && kill -0 "$(cat "$run/run.pid")" 2>/dev/null; then
			echo "run: $exp is already running (pid $(cat "$run/run.pid"))" >&2; exit 1
		fi
		setsid=$(command -v setsid || true)
		$setsid nohup "$here/run.sh" "$run" --slots "$slots" >> "$run/run.log" 2>&1 < /dev/null &
		echo $! > "$run/run.pid"
		if [ -n "$setsid" ]; then stop="kill -- -$!   (the whole session: parallel, chunks, JVMs)"
		else stop="pkill -f 'run-chunk.sh $run'; kill $!"; fi
		echo "started pid $! (log $run/run.log); stop: $stop"
	fi
	echo "progress: $here/status.sh $run"
	exit 0
fi

command -v parallel >/dev/null || { echo "run: needs GNU parallel" >&2; exit 2; }
echo "run: $exp, $(ls "$run/chunks" | wc -l | tr -d ' ') chunks on $slots"
ls "$run/chunks" | sed 's/\.jobs\.jsonl$//' |
	parallel --will-cite --sshlogin "$slots" --joblog "$run/joblog" --resume-failed --retries 3 \
		--line-buffer --tag "$here/run-chunk.sh" "$run" {}
rc=$?
echo "run: parallel exit $rc"

"$here/status.sh" "$run" || true
total=$(ls "$run/chunks" | wc -l | tr -d ' ')
finished=$(ls "$run/done" 2>/dev/null | grep -cv '\.tmp$' || true)
if [ "$finished" -eq "$total" ]; then
	if [ ! -f "$run/results.sqlite" ] || [ -n "$(find "$run/results" -newer "$run/results.sqlite" -type f)" ]; then
		"$here/reduce.sh" "$run" || rc=1
	else
		echo "run: results.sqlite is current; not reducing again"
	fi
fi
exit $rc
