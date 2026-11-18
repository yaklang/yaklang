# Correctness and reproducibility — status: partial (residual defect recorded)

Last updated 2026-11-18 10:45 +08:00.

This note replaces the earlier "verified" status. The frozen baselines are two
runs of one binary on one target, and they do not agree with each other, so a
single run cannot reproduce their union. That is measured below, not assumed.

## Gate

`check.py` requires every `(rule, file, line)` of the union of these reports:

- `perf-20261118/p6-revert-reset/debug/report.sarif`
- `perf-20261118/p6b-revert-reset/debug/report.sarif`

Multiplicity is the maximum seen in either report. The finding-count floor is
the smaller report total (7,178). An intersection, a smaller floor, or a
missing-site tolerance is not accepted. `check.py` now also prints
`baseline_self_missing`: how many union locations each frozen report itself
lacks. That number is the floor any candidate is measured against.

The gate also fails when the machine is not idle. Two load gates apply:
`machine_idle` (start-of-run 1-minute load average at most 4 of 32 cores) and
`machine_idle_scan` (at most 20% of the load samples taken every 15 s during the
scan above 14). A full-core run keeps ~10 cores busy; on a loaded machine the
wall clock stretches while the CPU work is flat, so a contended wall time must
not be reported as the cost of this code.

Both gates were fixed this round. `read_loadavg` used to read field 5 of
`/proc/loadavg`, which is the 5-minute average: the acceptance build itself uses
8 cores, so the 5-minute average was always above the limit right after it and
an idle machine failed the gate. It now reads the 1-minute value and the runner
waits (bounded to 20 minutes) for two consecutive quiet samples before starting;
when the machine never goes quiet it stops instead of recording a contended
number. A start-time sample also cannot describe the whole run, so the runner
now samples load every 15 s while the scan runs.

## Drift, measured

Symmetric difference between two runs of the same binary, same target:

| pair | run A | run B | A−B | B−A | symmetric |
| --- | ---: | ---: | ---: | ---: | ---: |
| p6 vs p6b (frozen baselines, pre-fix binary) | 5,146 | 5,147 | 37 | 38 | 75 |
| core-f vs core-g (final binary) | 5,142 | 5,155 | 9 | 22 | 31 |

The per-file Java import fix, the removal of the return-site type-name merge
and the removal of shared-blueprint mutation cut run-to-run drift from 75 to 31
locations (−59%). It did not reach zero.

Against the union (5,184 locations):

| run | findings | missing locations | missing occurrences |
| --- | ---: | ---: | ---: |
| p6-revert-reset (baseline) | 7,187 | 40 | 40 |
| p6b-revert-reset (baseline) | 7,178 | 39 | 49 |
| p7-final | 7,202 | 30 | 32 |
| core-c | 7,190 | 47 | 52 |
| core-e | 7,184 | 50 | 51 |
| core-f | 7,179 | 56 | 60 |
| core-g | 7,197 | 48 | 48 |
| core-f ∪ core-g | | 40 | 40 |
| accept-1420 (idle window) | 7,197 | 47 | 47 |
| accept-1452 (idle window, same binary) | 7,161 | 69 | 75 |

The two idle-window runs use the same binary and the same flags. Their reports
differ by 43 distinct locations (36 only in accept-1420, 7 only in accept-1452),
and their finding counts differ by 36 (7,197 versus 7,161, floor 7,178). Their
CPU seconds are nearly equal (5,921 versus 5,866) while the wall clock differs by
47 s (621.97 versus 668.87), which is the machine sharing its cores (9.56 versus
8.77 cores on average), not a change in the work done.

accept-1420 is the measured idle-window run: wall 621.97 s, peak 11.23 GiB,
average 9.56 cores, 10 of 11 gates passing (only this coverage gate fails).
Its start load was 1.22 and 8 of 42 in-scan samples were above 14.

Two runs of the final binary together still lack 40 union locations. Those 40
are where the old (order-dependent) IR produced a path that the deterministic
IR does not; each one has to be re-verified individually before the number may
be called a false positive.

## Root cause, established to the evidence level

Same binary, same target, two compilations produce different IR:

| item | p6 | p6b | delta |
| --- | ---: | ---: | ---: |
| `ir_codes` rows | 3,065,086 | 3,067,208 | +2,122 |
| Undefined (opcode 26) | 326,822 | 329,019 | +2,197 |
| ConstInst (opcode 5) | | | −236 |
| Make (opcode 12) | | | +249 |
| SideEffect (opcode 21) | | | −134 |
| Phi (opcode 18) | | | +80 |

Grouped by name the difference is concentrated in unresolved `APILocator`
(+1,932) and `LanguageUtil` (+434). The rest are `#<id>.method` renames and not
real differences.

Query layer is not the cause: on a frozen database the same rule run twice
returns identical values (`java-reflection-for-class-unsafe.sf`: 152 values
both times, 7.66 s then 0.56 s). Across the two frozen databases the same rule
differs by 19–23 locations.

Working hypothesis: while units build concurrently, a cross-package class name
that is looked up before its declaring unit registered the blueprint becomes an
`Undefined` placeholder, and which lookups miss depends on scheduling.
Next step: defer the miss in the Java frontend until every skeleton is
registered, instead of freezing a placeholder.

### Per-file shape of the drift (narrows the root cause)

Comparing `(file, opcode)` counts between p6 and p6b shows the drift is not
spread evenly: whole files flip between "resolved" and "all members Undefined".

| file | Undefined (p6 → p6b) |
| --- | ---: |
| `dotmarketing/auth/model/UserAttribute.java` | 2,092 → 42 |
| `dotmarketing/portlets/containers/ajax/util/ContainerAjaxUtil.java` | 19 → 2,069 |
| `portlets/hostvariable/model/HostVariable.java` | 21 → 1,646 |
| `dotcms/cube/filters/SimpleFilter.java` | 1,099 → 28 |
| `publisher/assets/bean/PushedAsset.java` | 570 → 15 |

A file that cannot see the declarations it references during its own body build
degrades every member access to `Undefined`; which files degrade changes per run.
The smallest visible delta is one instruction: `BinaryField.java` has one extra
`Make Object` (offset 2509) in p6 versus p6b, with the other 206 instructions
identical once value ids are stripped.

### Confirmed source-range race (2026-11-18)

The whole-file Undefined flips initially looked like missing declarations. Same-binary
DB comparisons show a concrete source-attribution race instead. `CreateBlueprintWithPkgName`
sets `Blueprint.Range` from the token that creates the blueprint. For a shared external
class, that can be the first file that imports it. `resolveMagicMethod` then replaced the
caller builder's `CurrentRange` with this blueprint range before emitting a missing
constructor placeholder. Scheduling therefore moved placeholder instructions between files.

| metric | before (`db1` / `db2`) | caller-range fix (`db8` / `db9`) |
| --- | ---: | ---: |
| Undefined `(file, opcode)` buckets / absolute delta | 290 / 4,214 | 223 / 606 |
| all opcode buckets / absolute delta | 1,231 / 9,598 | 1,103 / 3,873 |
| constructor-placeholder buckets / absolute delta | 64 / 3,123 | 10 / 10 |

Both old compiles had 1,069 `HashMap-constructor` placeholders. One attributed all of
them to `SimpleFilter.java`; the other attributed them all to `UserAttribute.java`.
After the fix, both compiles still had 1,069, distributed over 496 files with identical
per-file counts. The final code keeps a local blueprint declaration range only when the
caller has no range and the blueprint is not a virtual import. Virtual import ranges come
from import tokens and are not type declaration locations.

`TestBlueprintMagicConstructorKeepsCallSiteRange` checks caller range, real declaration
fallback, and virtual-import behavior. `TestJavaCompileUndefinedCountsAreStable` now
creates a `HashMap` use in 12 files and checks each file across 6 compile rounds. Both pass.
The remaining 606 Undefined and 3,873 total opcode deltas show that this is the main
constructor attribution race, not proof that all IR drift is gone.

### Struct-scan lazy-read hotspot

The interrupted acceptance run's goroutine dump showed 30 struct-scan workers waiting on
one `LazyInstruction.check`. Its initializer was reading variable offsets through
`GetVariableFromDB`. `StructQueryTarget.matchVariable` searched the whole in-memory index,
then file filtering called `LazyInstruction.GetRange`, which hydrated the full instruction
and its referenced values just to read its source path. The scan coordinator was blocked
sending another unit to the unbuffered worker channel.

`LazyInstruction.GetSourceFilePath` now reads the IR source hash and resolves the path
from the source cache without hydrating the instruction. File filtering caches paths by
source hash for that query. `TestFileFilterUsesLazySourceMetadataWithoutHydration` verifies
both include and exclude filters leave the instruction lazy.

The `accept-20261118-1745-magicfn` full scan ran for 2,183.872 seconds and peaked at
11.24 GiB before interruption. Its 1-minute machine load exceeded 14 in 51 of 146 samples,
so this run is not performance evidence. Its pprof captures identify the call chain only.

### Rejected hypotheses (measured earlier)

- Compile plan: identical twice, 1,558 units, 36,795 edges, 35 batches.
- Shared application editor stack: per-goroutine stacks still drifted (1,320 buckets / 7,552 instructions), so reverted.
- Duplicate file-body builds: 0 observed.
- Early Blueprint drain: drift worsened (2,041 buckets / 16,975 instructions), so reverted.

Reproduce with `determinism-20261118/analyze_ir_drift.py`:

```
python3 analyze_ir_drift.py <a-ssadb.db> <b-ssadb.db> <out-dir>
```

## Fixed in this round

0. The save queue no longer blocks forever after its context is cancelled
   (`chanx.FeedWithDone`, used by `dbcache.Save`). Each audit database's writer
   queue derives its context from the rule context; when a rule exceeds its
   budget, that context is cancelled, the queue's reader goroutine exits, and the
   input channel stays open and full. Every later `FeedBlock` then blocks
   forever, so a timed-out rule hung the whole scan instead of bailing. The
   evidence is `TestStartScan_RuleTimeout_BailsHeavyRule`, which hung 30–50 s
   before the fix (SIGQUIT stack in
   `final-validation-20261118/timeout-stack2.log`) and completes in ~1.5 s of
   scan time now, with 543 dropped queue items counted for the bailed rule.
   `dbcache/save_cancel_test.go` is red on the old code (10 s timeout) and green
   now; it also asserts that a live saver still keeps every queued item.
1. `ssaapi/java_file_import_test.go` proves the defect: two files in one
   package that import same-named classes from different packages both bound
   to the last registered import (`one` resolved to `two`). `GetBluePrint` now
   resolves an explicit import through this file's own `fullTypeNameMap`
   (`ReadImportTypeWithPkg`, then the package library), and returns nil when it
   cannot resolve instead of borrowing another file's import.
2. The return statement no longer merges the returned expression's inferred
   type names into the method's declared return type. That merge produced 385
   `java.sql.Connection` locations against the baseline's 41, and inflated the
   review stage from 510 s to 610 s. `struct_connection_condition_test.go` is
   back to the declared-return-type semantics (only `open` matches).
3. `MergeFullTypeNameForType` returns a value-local type view
   (`Blueprint.WithValueTypeNames`) instead of writing inferred names into the
   shared class declaration.

## Evidence roots

- `recheck-20261118-core-{c,e,f,g}/acceptance.{txt,json}` — gates, stages,
  load average, CPU seconds.
- `determinism-20261118/ir-drift.json`, `analyze_ir_drift.py` — IR delta.
- `determinism-20261118/regression-tests.log` — package test results.
- `recheck-20261118-0731/strict-gate-audit.json` — the earlier per-run audit.

## The frozen union baseline no longer describes the rule corpus (2026-11-18)

Upstream commit `b7868347b1 fix(syntaxflow): narrow four source rules that
over-match` (2026-11-18 15:32) deliberately rewrote four source-mode rules. Its
own measurement on dotCMS/core: URI credentials 1684 -> 0, HostnameVerifier
24 -> 0, empty TrustManager 13 -> 0, ScriptEngine.eval 54 -> 5.

The p6/p6b reports were produced at 05:56 and 06:08, before that commit, so the
union still requires 1,620 URI-credential locations that the new rule
intentionally stopped reporting. On the 2026-11-18 20:12 rerun the coverage gate
reported 326 missing locations / 1,768 occurrences; 1,687 of them belong to the
three narrowed source rules (URI 1618, ScriptEngine 50, TrustManager 19).

Consequence: `finding_coverage` cannot be satisfied by any build that contains
`b7868347b1`. The baseline must be re-frozen from two idle runs of the current
rule corpus before the gate means anything again. Until then, read a coverage
failure as "compare per rule", not as "the branch lost findings".

The residual 81 occurrences (Java Lang unchecked API 36, Class.forName 26,
J2EE thread 11, Java IO 6, one each for Java session write and reflection)
came from SSA/struct rules that ran `status=partial` with `work_visited=150xxx`
under a machine at load 169. Those are unverified, not proven regressions.

## yaklang target: WAL checkpoint thrash, not a deadlock (2026-11-18)

The Go target (`main/`, 3.29 M lines) did not finish. Review reached 89% at
21:56 and did not move for 45 minutes at 1% instantaneous CPU. The evidence
shows a 4.27 GB WAL being written back into a 10.1 GB database at 1.6-3.3 MB/s
(`write_bytes` deltas, unchanged WAL mtime, growing `ssadb.db` mtime), plus 31
`database is locked` errors and one `FlushAuxSavers: index store flush failed`.

The goroutine dump (`yaklang/analysis-goroutine-stall.txt`) has 692 goroutines:
680 parked in `select` (322 of them `utils.CacheExWithKey` -> ttlcache cleanup),
and exactly one inside SQLite — the main goroutine, 17 minutes in a gorm `Exec`
-> `sqlite3_step`. So the scan is serialized behind one write, not deadlocked on
a Go mutex. Peak HWM was 25.54 GiB, above the pre-fix 24.7 GiB OOM point.

Open questions for the next session: why a single flush needs to rewrite a 4 GB
WAL, and whether the per-batch IR cleanup should delete rows in bounded chunks
instead of one statement.

## Three-target rerun on the rebased branch (2026-11-18 20:05-22:56)

Binary built from `2019699094` (branch) on top of `origin/main` `67ec2da6fd`.

| target | wall | peak RSS | findings | exit | note |
| --- | ---: | ---: | ---: | ---: | --- |
| core | 2,048.4 s | 12.91 GiB | 5,471 | 0 | machine stolen: 3.06 cores average, load peak 169 |
| yaklang | 6,903.0 s | 25.54 GiB | 2,000 | -15 | killed at review 89%, WAL thrash |
| flink | 887.4 s | 12.73 GiB | 4,150 | 0 | first measurement, 9.50 cores average |

core's CPU work did not grow: 5,970.9 s user versus 5,921 s in the idle
`accept-1420` run (+0.8%). Only the wall clock grew, because other sessions kept
the 32-core host busy.
