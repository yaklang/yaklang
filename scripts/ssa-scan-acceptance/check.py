#!/usr/bin/env python3
"""Fail closed on missing findings, incomplete scans, or a performance limit.

The approved baseline is the union of two frozen full-core reports. Every
(rule, file, line) occurrence is required, using the largest multiplicity seen
in either report. The finding-count floor is the smaller report total. Known
nondeterminism remains a failure: neither an intersection nor a missing-site
tolerance can establish preservation of the approved baseline.

The review `risks` field is a legacy query-result counter, not the report count.
"""
import argparse
from collections import Counter
from datetime import datetime
import json
from pathlib import Path
import re
import sys

ROOT = Path('/mnt/data/scan-outputs/perf-core-yaklang')
BASELINE_REPORTS = [
    ROOT / 'perf-20261118/p6-revert-reset/debug/report.sarif',
    ROOT / 'perf-20261118/p6b-revert-reset/debug/report.sarif',
]
REFERENCES = {
    'ab21': (769.155, 12967004, 0),
    'ab22': (987.841, 13691600, 0),
    'unpatched-interrupted': (991.075, 27919364, -15),
    'fix2': (1601.802, 16085612, 0),
    'type-view-v4': (726.948, 15699444, 0),
}
STAGE = re.compile(r'\[code-scan\] stage .*\((\w+)\) status=(\w+) duration_ms=(\d+) rules=(\d+) risks=(\d+)')


def stage_durations(log_path):
    stages = {}
    with Path(log_path).open(errors='replace') as handle:
        for line in handle:
            match = STAGE.search(line)
            if match:
                phase, status, millis, rules, risks = match.groups()
                stages[phase] = dict(status=status, duration_ms=int(millis), rules=int(rules), risks=int(risks))
    return stages


def normalized_path(path):
    return re.sub(r'^/scan-project\([^)]*\)', '', path)


def read_findings(path):
    data = json.loads(Path(path).read_text())
    findings = Counter()
    count = 0
    if data.get('version') == '2.1.0' and isinstance(data.get('runs'), list):
        for run in data['runs']:
            for risk in run.get('results', []):
                count += 1
                rule = risk['ruleId']
                locations = risk.get('locations', [])
                if not locations:
                    findings[(rule, '', 0)] += 1
                for loc in locations:
                    physical = loc['physicalLocation']
                    findings[(rule, normalized_path(physical['artifactLocation']['uri']),
                              int(physical.get('region', {}).get('startLine', 0)))] += 1
    elif isinstance(data.get('Risks'), dict) and 'RiskNums' in data:
        if data['RiskNums'] != len(data['Risks']):
            raise ValueError('IRify RiskNums does not match Risks')
        for risk in data['Risks'].values():
            count += 1
            findings[(risk['rule_name'], normalized_path(risk['code_source_url']), int(risk['line']))] += 1
    else:
        raise ValueError(f'unrecognized report schema: {path}')
    return count, findings


def union_baseline(baselines):
    """Return the count floor and maximum occurrence count at every location."""
    if isinstance(baselines, tuple):
        baselines = [baselines]
    if not baselines:
        raise ValueError('at least one baseline report is required')
    totals = [count for count, _ in baselines]
    required = Counter()
    for _, findings in baselines:
        required |= findings
    return min(totals), required, totals


def read_loadavg(path):
    """Return [(phase, timestamp, oneMinuteLoad)] from the runner's load record.

    A record line is `phase timestamp load1 load5 load15` (cut -d' ' -f1-3 of
    /proc/loadavg). Index 2 is the one-minute average; index 3 would be the
    five-minute one, which still carries the acceptance build's load and would
    fail an idle machine for our own build.
    """
    if not path.exists():
        return []
    rows = []
    for line in path.read_text().splitlines():
        parts = line.split()
        if len(parts) >= 5:
            try:
                rows.append((parts[0], parts[1], float(parts[2])))
            except ValueError:
                continue
    return rows


def read_load_samples(path):
    """Return [(unix_seconds, load1)] samples taken while the scan ran."""
    if not path.exists():
        return []
    rows = []
    for line in path.read_text().splitlines():
        parts = line.split()
        if len(parts) != 2:
            continue
        try:
            rows.append((int(parts[0]), float(parts[1])))
        except ValueError:
            continue
    return rows


def baseline_self_missing(baselines, union_findings):
    """How many union locations each baseline itself lacks.

    The frozen reports are two runs of one binary on one target. If a baseline
    lacks locations its sibling has, the union cannot be reproduced by any
    single run, so this number is the floor any candidate is measured against.
    """
    if isinstance(baselines, tuple):
        baselines = [baselines]
    return [dict(baseline=index,
                 distinct_locations=len(union_findings - findings),
                 occurrences=sum((union_findings - findings).values()))
            for index, (_, findings) in enumerate(baselines)]


def evaluate(measure, stages, actual, baselines, max_wall=660.0, max_peak_mib=14336.0):
    count, findings = actual
    baseline_count, baseline_findings, baseline_totals = union_baseline(baselines)
    missing = baseline_findings - findings
    added = findings - baseline_findings
    gates = []

    def gate(name, passed, detail):
        gates.append(dict(gate=name, passed=bool(passed), detail=detail))

    gate('exit_code', measure['exit_code'] == 0, f"exit={measure['exit_code']}")
    gate('stages_complete', all(stages.get(s, {}).get('status') == 'succeeded'
                               for s in ('collect', 'inspect', 'review', 'analyze')),
         'all four final stage summaries must say succeeded')
    wall, peak = measure['wall_seconds'], measure['peak_rss_kib']
    gate('wall', 0 < wall <= max_wall, f'wall={wall:.3f}s limit={max_wall:.3f}s')
    gate('peak_rss', 0 < peak <= max_peak_mib * 1024, f'peak={peak}KiB limit={int(max_peak_mib*1024)}KiB')
    review = stages.get('review', {})
    gate('review_rules', review.get('rules') == 112, f"rules={review.get('rules')} expected=112")
    gate('legacy_review_counter', review.get('risks', -1) >= 173735,
         f"legacy result-counter={review.get('risks')} floor=173735; not the report finding count")
    gate('finding_count', count >= baseline_count,
         f'findings={count} floor={baseline_count} baseline_runs={baseline_totals}')
    gate('finding_coverage', not missing,
         f'missing baseline occurrences={sum(missing.values())} distinct locations={len(missing)}; zero required')
    return {
        'gates': gates, 'passed': all(g['passed'] for g in gates),
        'actual_findings': count, 'baseline_findings': baseline_count,
        'baseline_runs': baseline_totals, 'baseline_locations': len(baseline_findings),
        'baseline_occurrences': sum(baseline_findings.values()), 'baseline_mode': 'union',
        'baseline_self_missing': baseline_self_missing(baselines, baseline_findings),
        'missing': [dict(rule=k[0], path=k[1], line=k[2], count=v) for k, v in sorted(missing.items())],
        'added': [dict(rule=k[0], path=k[1], line=k[2], count=v) for k, v in sorted(added.items())],
        'deltas': {name: dict(wall_seconds=round(wall - ref_wall, 3),
                             peak_rss_kib=peak-ref_peak,
                             peak_rss_gib=round((peak-ref_peak)/2**20, 4),
                             reference_exit=rc)
                   for name, (ref_wall, ref_peak, rc) in REFERENCES.items()},
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--run', type=Path, required=True)
    parser.add_argument('--baseline-report', type=Path, action='append',
                        help='repeat for at least two distinct frozen reports; all locations are required')
    parser.add_argument('--max-wall', type=float, default=660.0)
    parser.add_argument('--max-peak-mib', type=float, default=14336.0)
    args = parser.parse_args()
    run = args.run.resolve()
    measure = json.loads((run/'measure.json').read_text())
    stages = stage_durations(run/'scan.log')
    report = run/'debug/report.sarif'
    if not report.exists():
        report = run/'report.json'
    baselines = args.baseline_report or BASELINE_REPORTS
    if len({path.resolve() for path in baselines}) < 2:
        raise ValueError('at least two distinct baseline reports are required')
    if any(path.resolve() == report.resolve() for path in baselines):
        raise ValueError('the candidate report cannot be its own baseline')
    evaluated = evaluate(measure, stages, read_findings(report),
                         [read_findings(path) for path in baselines],
                         args.max_wall, args.max_peak_mib)
    profiles = {}
    for kind in ('cpu-pprof', 'memory-pprof', 'block-pprof', 'mutex-pprof', 'goroutine-pprof'):
        profiles[kind] = [str(p) for p in sorted((run/'debug'/kind).glob('*.prof')) if p.stat().st_size]
    evaluated['gates'].append(dict(gate='profiles', passed=all(profiles.values()),
                                    detail='nonempty CPU, heap, block, mutex and goroutine profiles'))
    # A full-core run keeps ~10 cores busy. On a machine that also runs another
    # build or scan the wall clock stretches while the CPU work stays flat, so a
    # contended number must not be read as the cost of this code. The limit is
    # the start-of-run 1-minute load average (4 of 32 cores).
    loads = read_loadavg(run/'loadavg.txt')
    if loads:
        start_load = loads[0][2]
        evaluated['gates'].append(dict(
            gate='machine_idle', passed=start_load <= 4.0,
            detail=(f'start 1min-load={start_load:.2f} limit=4.00; '
                    f"cpu={measure.get('cpu_percent')}% user={measure.get('user_seconds')}s "
                    '(wall only comparable on an idle machine)')))
        evaluated['loadavg'] = [dict(phase=phase, time=stamp, load1=value)
                                for phase, stamp, value in loads]
    # The start sample is one instant. A competing build that begins after it
    # still stretches the wall clock, so also judge every sample taken while
    # the scan ran. This scan alone keeps ~10 cores busy, so any sample above
    # 14 means other work shared the machine. A short burst (under a fifth of
    # the run) adds a few seconds at most; a sustained one makes the wall clock
    # describe the other job, not this code, so bound the share of bad samples
    # instead of the single peak.
    samples = read_load_samples(run/'loadavg-samples.txt')
    if samples:
        values = [value for _, value in samples]
        peak = max(values)
        contended = sum(1 for value in values if value > 14.0)
        share = contended / len(values)
        evaluated['gates'].append(dict(
            gate='machine_idle_scan', passed=share <= 0.2,
            detail=(f'peak 1min-load while the scan ran={peak:.2f}, samples above 14.00='
                    f'{contended}/{len(values)} ({share:.0%}) limit=20% '
                    '(this scan keeps ~10 cores busy; the rest is other work)')))
        evaluated['load_samples'] = [dict(time=stamp, load1=value) for stamp, value in samples]
    evaluated['passed'] = all(g['passed'] for g in evaluated['gates'])
    result = dict(generated_at=datetime.now().astimezone().isoformat(), run=str(run),
                  measure=measure, stages=stages, profiles=profiles,
                  report=str(report), baseline_reports=[str(path) for path in baselines], **evaluated)
    (run/'acceptance.json').write_text(json.dumps(result, indent=2, ensure_ascii=False)+'\n')
    for gate in result['gates']:
        print(f"[{'PASS' if gate['passed'] else 'FAIL'}] {gate['gate']}: {gate['detail']}")
    print('deltas:', json.dumps(result['deltas'], ensure_ascii=False))
    print('stages:', json.dumps(stages, ensure_ascii=False))
    print('RESULT:', 'PASS' if result['passed'] else 'FAIL')
    return 0 if result['passed'] else 1


if __name__ == '__main__':
    try:
        sys.exit(main())
    except (OSError, ValueError, KeyError, TypeError) as error:
        print(f'acceptance input error: {error}', file=sys.stderr)
        sys.exit(2)
