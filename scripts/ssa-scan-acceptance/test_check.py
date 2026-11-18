import copy
from collections import Counter
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

import check


class AcceptanceTests(unittest.TestCase):
    def setUp(self):
        self.measure = {'wall_seconds': 590.0, 'peak_rss_kib': 13*2**20, 'exit_code': 0}
        self.stages = {name: {'status': 'succeeded', 'duration_ms': 1, 'rules': 0, 'risks': 0}
                       for name in ('collect', 'inspect', 'review', 'analyze')}
        self.stages['review'].update(rules=112, risks=173735)
        self.findings = (2, Counter({('rule-a', '/a.java', 1): 1, ('rule-b', '/b.java', 2): 1}))
        base = Path(os.environ.get('TMPDIR', '/mnt/data/cache/go-tmp'))
        base.mkdir(parents=True, exist_ok=True)
        self.tmp = tempfile.TemporaryDirectory(dir=base)
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)

    def evaluate(self):
        return check.evaluate(self.measure, self.stages, self.findings, self.findings)

    def test_both_performance_limits_and_findings_must_pass(self):
        self.assertTrue(self.evaluate()['passed'])
        self.measure['wall_seconds'] = 661
        self.assertFalse(self.evaluate()['passed'])
        self.measure['wall_seconds'] = 590
        self.measure['peak_rss_kib'] = 15*2**20
        self.assertFalse(self.evaluate()['passed'])

    def test_signal_exit_or_missing_stage_cannot_pass(self):
        self.measure['exit_code'] = -9
        self.assertFalse(self.evaluate()['passed'])
        self.measure['exit_code'] = 0
        del self.stages['review']
        self.assertFalse(self.evaluate()['passed'])

    def test_legacy_result_counter_is_not_exported_risk_count(self):
        result = self.evaluate()
        self.assertTrue(result['passed'])
        self.assertEqual(result['actual_findings'], 2)
        self.stages['review']['risks'] = 173734
        self.assertFalse(self.evaluate()['passed'])

    def test_equal_counts_do_not_hide_lost_findings(self):
        other = (2, Counter({('rule-c', '/a.java', 1): 2}))
        result = check.evaluate(self.measure, self.stages, other, self.findings)
        self.assertFalse(result['passed'])
        self.assertEqual(sum(row['count'] for row in result['missing']), 2)

    def test_duplicate_occurrences_are_not_collapsed(self):
        baseline = (3, Counter({('rule-a', '/a.java', 1): 2, ('rule-b', '/b.java', 2): 1}))
        actual = (3, Counter({('rule-a', '/a.java', 1): 1, ('rule-b', '/b.java', 2): 2}))
        result = check.evaluate(self.measure, self.stages, actual, baseline)
        self.assertFalse(result['passed'])
        self.assertEqual(result['missing'], [dict(rule='rule-a', path='/a.java', line=1, count=1)])

    def test_extra_findings_clear_the_floor_but_never_hide_missing(self):
        actual = (3, self.findings[1] + Counter({('rule-c', '/c.java', 3): 1}))
        result = check.evaluate(self.measure, self.stages, actual, self.findings)
        self.assertTrue(result['passed'])
        self.assertEqual(result['missing'], [])
        lost = (3, Counter({('rule-c', '/c.java', 3): 3}))
        result = check.evaluate(self.measure, self.stages, lost, self.findings)
        self.assertFalse(result['passed'])
        self.assertEqual(sum(row['count'] for row in result['missing']), 2)

    def test_union_requires_locations_found_in_only_one_baseline(self):
        run_a = (2, Counter({('rule-a', '/a.java', 1): 1, ('rule-b', '/b.java', 2): 1}))
        run_b = (2, Counter({('rule-a', '/a.java', 1): 1, ('rule-c', '/c.java', 3): 1}))
        for candidate in (run_a, run_b):
            self.assertFalse(check.evaluate(self.measure, self.stages, candidate,
                                            [run_a, run_b])['passed'])
        full = (3, run_a[1] | run_b[1])
        result = check.evaluate(self.measure, self.stages, full, [run_a, run_b])
        self.assertTrue(result['passed'])
        self.assertEqual(result['baseline_findings'], 2)
        self.assertEqual(result['baseline_locations'], 3)
        self.assertEqual(result['baseline_mode'], 'union')
        self.assertEqual(result['baseline_self_missing'], [
            dict(baseline=0, distinct_locations=1, occurrences=1),
            dict(baseline=1, distinct_locations=1, occurrences=1),
        ])

    def test_union_uses_maximum_multiplicity_and_minimum_report_count(self):
        run_a = (2, Counter({('rule-a', '/a.java', 1): 1, ('rule-b', '/b.java', 2): 1}))
        run_b = (4, Counter({('rule-a', '/a.java', 1): 2, ('rule-b', '/b.java', 2): 1,
                            ('rule-c', '/c.java', 3): 1}))
        result = check.evaluate(self.measure, self.stages, run_b, [run_a, run_b])
        self.assertTrue(result['passed'])
        self.assertEqual(result['baseline_findings'], 2)
        actual = (4, Counter({('rule-a', '/a.java', 1): 1, ('rule-b', '/b.java', 2): 2,
                              ('rule-c', '/c.java', 3): 1}))
        lost = check.evaluate(self.measure, self.stages, actual, [run_a, run_b])
        self.assertFalse(lost['passed'])
        self.assertEqual(lost['missing'], [dict(rule='rule-a', path='/a.java', line=1, count=1)])

    def test_no_missing_location_tolerance_is_accepted(self):
        with self.assertRaises(TypeError):
            check.evaluate(self.measure, self.stages, self.findings, self.findings,
                           max_missing_locations=26)
        result = subprocess.run([sys.executable, '-B', str(Path(check.__file__)),
                                 '--run', str(self.root), '--max-missing-locations', '26'],
                                capture_output=True, text=True)
        self.assertEqual(result.returncode, 2)
        self.assertIn('unrecognized arguments', result.stderr)

    def test_loadavg_parser_records_one_minute_load(self):
        path = self.root/'loadavg.txt'
        path.write_text('start 2026-11-18T10:00:00+08:00 9.13 7.24 9.01\n'
                        'end 2026-11-18T10:10:00+08:00 12.0 16.0 15.0\n')
        self.assertEqual(check.read_loadavg(path), [
            ('start', '2026-11-18T10:00:00+08:00', 9.13),
            ('end', '2026-11-18T10:10:00+08:00', 12.0),
        ])

    def test_load_samples_parser_takes_one_minute_load(self):
        path = self.root/'loadavg-samples.txt'
        path.write_text('1763452800 10.5\n1763452815 12.25\nbogus\n')
        self.assertEqual(check.read_load_samples(path),
                         [(1763452800, 10.5), (1763452815, 12.25)])
        self.assertEqual(check.read_load_samples(self.root/'absent.txt'), [])

    def test_empty_loadavg_record_is_not_a_comparable_measurement(self):
        self.assertEqual(check.read_loadavg(self.root/'absent.txt'), [])
        path = self.root/'empty-loadavg.txt'
        path.write_text('bad timestamp no-load\n')
        self.assertEqual(check.read_loadavg(path), [])

        sarif = {'version': '2.1.0', 'runs': [{'results': [{'ruleId': 'a', 'locations': [
            {'physicalLocation': {'artifactLocation': {'uri': '/scan-project(old)/src/A.java'}, 'region': {'startLine': 2}}}]}]}]}
        irify = {'RiskNums': 1, 'Risks': {'id': {'rule_name': 'a', 'code_source_url': '/scan-project(new)/src/A.java', 'line': 2}}}
        a, b = self.root/'a.sarif', self.root/'b.json'
        a.write_text(json.dumps(sarif)); b.write_text(json.dumps(irify))
        self.assertEqual(check.read_findings(a), check.read_findings(b))
        b.write_text('{"risk_details": []}')
        with self.assertRaises(ValueError): check.read_findings(b)
        irify['RiskNums'] = 2
        b.write_text(json.dumps(irify))
        with self.assertRaises(ValueError): check.read_findings(b)

    def test_progress_is_not_a_final_stage_summary(self):
        log = self.root/'scan.log'
        log.write_text('[code-scan] 语义检测 (review) stage=100% overall=100%\n')
        self.assertEqual(check.stage_durations(log), {})
        log.write_text('[INFO] [code-scan] stage 语义检测 (review) status=succeeded duration_ms=12 rules=112 risks=173735\n')
        self.assertEqual(check.stage_durations(log)['review']['risks'], 173735)

    def test_kernel_measurement_records_failed_child_and_refuses_overwrite(self):
        log, metrics = self.root/'child.log', self.root/'child.json'
        cmd = [sys.executable, '-B', str(Path(__file__).with_name('measure.py')),
               '--label', 'self-test', '--log', str(log), '--json', str(metrics), '--',
               sys.executable, '-B', '-c', 'import sys; print("child evidence"); sys.exit(7)']
        result = subprocess.run(cmd, capture_output=True, text=True)
        self.assertNotEqual(result.returncode, 0)
        measured = json.loads(metrics.read_text())
        self.assertEqual(measured['exit_code'], 7)
        self.assertGreater(measured['peak_rss_kib'], 0)
        self.assertGreater(measured['wall_seconds'], 0)
        self.assertIn('child evidence', log.read_text())
        before = log.read_bytes()
        again = subprocess.run(cmd, capture_output=True, text=True)
        self.assertNotEqual(again.returncode, 0)
        self.assertEqual(before, log.read_bytes())


if __name__ == '__main__':
    unittest.main()
