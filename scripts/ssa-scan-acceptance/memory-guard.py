#!/usr/bin/env python3
"""Run a command under a resident-set ceiling.

The yaklang self-scan reaches 27 GiB inside one batch. That is far past what a
shared 32 GiB machine can take: free drops to 0, swap fills, and every other
process on the box stalls. This wrapper samples the child's RSS and stops it at
a ceiling, after saving a heap profile, so a run answers "what holds the memory
at 12 GiB" instead of "what survives at 27 GiB" while the machine is dying.

The profile is written before the kill: the point of the ceiling is to look at
the state just below it, not at a post-mortem after the OOM killer.

Usage:
  memory-guard.py --limit-gib 12 --out DIR [--pprof-log FILE] -- CMD ARGS...

Writes DIR/guard.json with the peak RSS, the stop reason and the sample trail.
Exit code: the child's, or 137 when the guard stopped it.
"""

import argparse
import json
import os
import signal
import subprocess
import sys
import time
import urllib.request

GiB = 1024 ** 3  # bytes; the limit and the trail are both in GiB
POLL_SECONDS = 5.0
TERM_GRACE_SECONDS = 20.0


def iter_children(pid):
    """The child plus every descendant, because the yak CLI forks helpers.

    The visited set is required, not defensive: /proc/<pid>/task/<pid>/children
    of a busy process repeats descendants, and recursing into repeats turns one
    400 MB process tree into a 472 GiB "measurement".
    """
    out = []
    seen = set()
    stack = [pid]
    while stack:
        cur = stack.pop()
        if cur in seen:
            continue
        seen.add(cur)
        out.append(cur)
        try:
            with open(f"/proc/{cur}/task/{cur}/children", "r") as f:
                stack.extend(int(c) for c in f.read().split())
        except (OSError, ValueError):
            continue
    return out


def rss_breakdown(pid):
    """[(bytes, pid, comm)] for the tree, largest first."""
    rows = []
    for p in iter_children(pid):
        try:
            comm, rss = "?", 0
            with open(f"/proc/{p}/status", "r") as f:
                for line in f:
                    if line.startswith("VmRSS:"):
                        rss = int(line.split()[1]) * 1024
                        break
            with open(f"/proc/{p}/comm", "r") as f:
                comm = f.read().strip()
        except (OSError, ValueError):
            continue
        rows.append((rss, p, comm))
    rows.sort(reverse=True)
    return rows


def rss_bytes(pid):
    return sum(r[0] for r in rss_breakdown(pid))


def pprof_base(pprof_log):
    """The first line of the debug log holds the listen address."""
    if not pprof_log or not os.path.exists(pprof_log):
        return None
    try:
        with open(pprof_log, "r", errors="replace") as f:
            first = f.readline()
    except OSError:
        return None
    for token in first.replace("\t", " ").split():
        if token.startswith("127.0.0.1:") or token.startswith("0.0.0.0:"):
            return "http://" + token.replace("0.0.0.0", "127.0.0.1")
    return None


def save_profile(base, out_dir, samples):
    if not base:
        return None
    path = os.path.join(out_dir, f"heap-ceiling-{samples}.prof")
    try:
        with urllib.request.urlopen(base + "/debug/pprof/heap", timeout=120) as r:
            data = r.read()
        with open(path, "wb") as f:
            f.write(data)
        return path
    except Exception as e:  # noqa: BLE001 - diagnostics must never mask the stop
        print(f"memory-guard: heap profile failed: {e}", file=sys.stderr)
        return None


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--limit-gib", type=float, default=12.0)
    ap.add_argument("--out", required=True)
    ap.add_argument("--pprof-log", default="")
    ap.add_argument("--label", default="")
    ap.add_argument("cmd", nargs=argparse.REMAINDER)
    args = ap.parse_args()

    cmd = args.cmd[1:] if args.cmd and args.cmd[0] == "--" else args.cmd
    if not cmd:
        ap.error("no command")

    os.makedirs(args.out, exist_ok=True)
    limit = int(args.limit_gib * GiB)

    started = time.time()
    child = subprocess.Popen(cmd, start_new_session=True)
    peak = 0
    peak_at = 0.0
    last_rows = []
    samples = 0
    trail = []
    stop_reason = "child-exit"

    try:
        while True:
            if child.poll() is not None:
                break
            rows = rss_breakdown(child.pid)
            rss = sum(r[0] for r in rows)
            last_rows = rows
            samples += 1
            elapsed = time.time() - started
            if rss > peak:
                peak, peak_at = rss, elapsed
            # Keep a coarse trail: one line per GiB step, so the shape of the
            # growth is visible without a 300-line file.
            if not trail or rss - trail[-1]["rss_bytes"] > GiB // 2:
                trail.append({"t": round(elapsed, 1), "rss_gib": round(rss / GiB, 2), "rss_bytes": rss})
            if rss > limit:
                stop_reason = "guard-limit"
                base = pprof_base(args.pprof_log)
                prof = save_profile(base, args.out, samples)
                print(
                    f"memory-guard: rss {rss / GiB:.2f} GiB > {args.limit_gib:.2f} GiB "
                    f"at {elapsed:.0f}s, stopping (profile={prof})",
                    file=sys.stderr,
                )
                try:
                    os.killpg(child.pid, signal.SIGTERM)
                except OSError:
                    pass
                deadline = time.time() + TERM_GRACE_SECONDS
                while time.time() < deadline and child.poll() is None:
                    time.sleep(0.5)
                if child.poll() is None:
                    try:
                        os.killpg(child.pid, signal.SIGKILL)
                    except OSError:
                        pass
                break
            time.sleep(POLL_SECONDS)
    finally:
        try:
            code = child.wait(timeout=60)
        except subprocess.TimeoutExpired:
            os.killpg(child.pid, signal.SIGKILL)
            code = child.wait()

    for step in trail:
        step.pop("rss_bytes", None)
    record = {
        "label": args.label,
        "limit_gib": args.limit_gib,
        "peak_rss_gib": round(peak / GiB, 2),
        "peak_at_seconds": round(peak_at, 1),
        "samples": samples,
        "stop_reason": stop_reason,
        "exit_code": code,
        "wall_seconds": round(time.time() - started, 1),
        "trail": trail,
        "processes_at_peak": len(last_rows),
        "top_at_peak": [
            {"rss_gib": round(r[0] / GiB, 2), "pid": r[1], "comm": r[2]} for r in last_rows[:5]
        ],
    }
    with open(os.path.join(args.out, "guard.json"), "w") as f:
        json.dump(record, f, indent=2)
    print(json.dumps(record, indent=2))
    if stop_reason == "guard-limit":
        return 137
    return code if code >= 0 else 128 - code


if __name__ == "__main__":
    sys.exit(main())