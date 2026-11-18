#!/usr/bin/env python3
"""Measure exactly one child; keep the kernel peak RSS even for a signal exit."""
import argparse
from datetime import datetime
import json
import os
from pathlib import Path
import re
import resource
import shlex
import signal
import subprocess
import sys
import threading
import time
import urllib.request

ENV_KEYS = ('GOCACHE', 'GOMODCACHE', 'GOTMPDIR', 'TMPDIR', 'YAKIT_HOME', 'GOMEMLIMIT', 'GOGC', 'GOMAXPROCS')


def now():
    return datetime.now().astimezone().isoformat(timespec='seconds')


def collect_profiles(pid, run, debug, stop):
    """Supplement built-in profiles with 30s CPU samples and peak-area heaps.

    The built-in CPU sample runs near each five-minute boundary. Start the
    external round 30s later, using the endpoint written by this exact run.
    Never request heap?gc=1: forcing GC would alter the memory measurement.
    """
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    started = time.monotonic()
    next_round = 330
    next_heap_kib = 12 * 2**20
    for folder in ('cpu', 'mem', 'goroutine'):
        (run/folder).mkdir(exist_ok=True)
    with (run/'rss.jsonl').open('x') as samples, (run/'profile-events.jsonl').open('x') as events:
        def fetch(address, kind, endpoint, label):
            path = run/kind/f'{label}.prof'
            try:
                with opener.open('http://'+address+'/debug/pprof/'+endpoint, timeout=45) as response:
                    data = response.read()
                if not data:
                    raise ValueError('empty profile')
                path.write_bytes(data)
                event = dict(time=now(), endpoint=endpoint, file=str(path), bytes=len(data), ok=True)
            except Exception as error:
                event = dict(time=now(), endpoint=endpoint, ok=False, error=str(error))
            events.write(json.dumps(event)+'\n')
            events.flush()

        while not stop.wait(1):
            try:
                status = Path(f'/proc/{pid}/status').read_text()
            except FileNotFoundError:
                break
            rss = re.search(r'^VmRSS:\s+(\d+) kB', status, re.M)
            hwm = re.search(r'^VmHWM:\s+(\d+) kB', status, re.M)
            if not rss:
                continue
            elapsed = time.monotonic()-started
            samples.write(json.dumps(dict(time=now(), elapsed_seconds=round(elapsed, 3), rss_kib=int(rss[1]), hwm_kib=int(hwm[1]) if hwm else None))+'\n')
            samples.flush()
            try:
                server_log = (debug/'pprof-server.log').read_text()
            except FileNotFoundError:
                continue
            addresses = re.findall(r'HTTP server on (127\.0\.0\.1:\d+)', server_log)
            if not addresses:
                continue
            address = addresses[-1]
            if int(rss[1]) >= next_heap_kib:
                label = f'{int(elapsed):06d}-rss-{next_heap_kib//2**20}GiB'
                fetch(address, 'mem', 'heap', label)
                next_heap_kib += 2**20
            if elapsed >= next_round:
                label = f'{int(elapsed):06d}'
                fetch(address, 'cpu', 'profile?seconds=30', label)
                fetch(address, 'mem', 'heap', label)
                fetch(address, 'goroutine', 'goroutine', label)
                next_round += 300


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--log', type=Path, required=True)
    parser.add_argument('--json', type=Path, required=True)
    parser.add_argument('--label', required=True)
    parser.add_argument('cmd', nargs=argparse.REMAINDER)
    args = parser.parse_args()
    cmd = args.cmd[1:] if args.cmd and args.cmd[0] == '--' else args.cmd
    if not cmd:
        parser.error('no command')
    if args.log.exists() or args.json.exists():
        parser.error('refusing to overwrite an existing measurement')
    started = now()
    clock = time.monotonic()
    stop = threading.Event()
    monitor = None
    with args.log.open('xb') as log:
        log.write((f'# label: {args.label}\n# started: {started}\n# command: {shlex.join(cmd)}\n# cwd: {os.getcwd()}\n').encode())
        for key in ENV_KEYS:
            log.write(f'# {key}={os.environ.get(key)}\n'.encode())
        log.flush()
        proc = subprocess.Popen(cmd, stdout=log, stderr=subprocess.STDOUT, start_new_session=True)

        def forward(sig, _frame):
            try:
                os.killpg(proc.pid, sig)
            except ProcessLookupError:
                pass

        signal.signal(signal.SIGINT, forward)
        signal.signal(signal.SIGTERM, forward)
        if 'code-scan' in cmd and '--debug' in cmd:
            debug = Path(cmd[cmd.index('--debug')+1])
            monitor = threading.Thread(target=collect_profiles, args=(proc.pid, args.json.parent, debug, stop), daemon=True)
            monitor.start()
        rc = proc.wait()
        wall = time.monotonic()-clock
        ended = now()
    stop.set()
    if monitor:
        monitor.join(timeout=50)
    usage = resource.getrusage(resource.RUSAGE_CHILDREN)
    record = dict(label=args.label, cmd=cmd, started=started, ended=ended,
                  wall_seconds=round(wall, 3), exit_code=rc,
                  peak_rss_kib=usage.ru_maxrss, peak_rss_mib=usage.ru_maxrss/1024,
                  peak_rss_gib=usage.ru_maxrss/2**20,
                  rss_source='Linux getrusage(RUSAGE_CHILDREN), exactly one child per invocation',
                  user_seconds=usage.ru_utime, sys_seconds=usage.ru_stime,
                  cpu_percent=round(100*(usage.ru_utime+usage.ru_stime)/wall, 2),
                  log=str(args.log), env={k:os.environ.get(k) for k in ENV_KEYS})
    with args.json.open('x') as handle:
        json.dump(record, handle, indent=2)
        handle.write('\n')
    print(json.dumps(record, indent=2), flush=True)
    return 0 if rc == 0 else 1


if __name__ == '__main__':
    sys.exit(main())
