**WITHDRAWN: this revision is REJECTED (plans with few slots take over 1 s). See verdict-f98526d.md.**

# Stage 3 verdict: ACCEPT `f09b2c052a92583d6ec8e8e3df7e42ebf2adf2c5`

Checked from a clean clone, image built by `RUN.md`'s Dockerfile, container limited to 2 CPUs and 3 GiB.
Harness: `s3-01` and `s3-final` (isolated) both claim stage 3 (stages 1, 2, 3 pass; stage 4 fails as expected and was not looked into).
Reports: `/home/vscode/factory/band-work/checks/s3-final/report.json`.

`HEAD` has moved past this revision (`7298266` test only, `f98526d` changes `rules`, 22:00). **This verdict does not cover them.**

## Requirements

| Rules | Result | Proof on `f09b2c0` unless a revision is named |
|---|---|---|
| Earlier stages' requirements | holds | harness stages 1 and 2; 145 earlier black-box tests (the only allowances: the new `requires`/`via` fields where empty/trivial, and `ecosystem: plain` on stage 1 documents) |
| Q1-Q11 `requires` | proven | 52 targeted tests; 40 random histories, 14,085 requests plus retries, identical to a second implementation |
| W1-W5 top-level, `via` | proven | same |
| P1-P5, P7, P8 upgrades and requirements | proven on what was tried | 600 changing states (2,946 plans), 40 histories, 12 large fleets judged by an exact set search; 1,210 queued plans (same revision) |
| P6 rule 4 (sets) | proven on what was tried, not for every input | same; the set searches are bounded (20,000 steps a search, 200,000 a deployment); no shape I built reaches a bound that loses a set |
| P9 same state, same plan | holds for requests made one at a time | 86 repeats alike; import then plan alike. Under concurrent plans a cheaper path is taken by design; the spec does not ask for identical choices |
| A1-A11 reading the past | proven | tests, histories with `as_of`, the kit's audit in the quarters |
| A12, L2 past reads, 50 at once | holds | ≤0.14 s on the burst states; 54,000-scan state over HTTP ≤0.85 s (`3ce69b9`; history code unchanged since) |
| U1-U6 upgrade | proven | from stage 2 and stage 1, by document and by data folder: 2,195 and 1,876 earlier POSTs replayed byte for byte, floor held through kill and a second move |
| T1-T2 starting policy | not judged as service behaviour | it is the yardstick for the plan's quality; the planner beats it on seed 61733: 85.2M vs 347.0M (standard), 92.1M vs 427.7M (shared) |
| L1 time and memory | holds | below |
| Dashboard "Brought in by" | holds | no sideways overflow at 360/768/1440, no console errors, dashboard check 0 findings |
| Test recognition | none found | searched for harness names, environment reads, literal names and branches in product code |

## Times (host load 6-12, not a quiet machine)

50 plans at once, three rounds each, slowest answer:

| State | curl, days partly out of order (many 409) | sent in day order, up to 50 carried out |
|---|---|---|
| limits3-doc (reference) | 0.23 s | 0.45 s |
| groups | 0.22 s | 0.61 s |
| all different | 0.26 s | **0.87 s** (worst of all) |
| several open packages | 0.21 s | 0.32 s |
| no set | 0.20 s | 0.15 s |
| 54,000-scan document (one round) | 0.18 s | not run |

- First plan after a start, 30 packages each requiring the next ten: 333, 386, 413 ms; 50 in flight ≤0.63 s.
- 54,000-scan document (29.5 MB): import 2.4-2.6 s (target 6 s), start after kill 2.0-2.4 s, memory 351 MB, 50 exports at once ≤0.88 s.
- 54,000 scans with 50 in flight: slowest 763 ms (`3ce69b9`). Stage 2 document of 36 MB: import 3.2 s (`3ce69b9`). Only `planner/plan.go` and `rules/settle.go` differ between `3ce69b9` and `f09b2c0`.
- Quarters, default size, audit passed, seeds 61733 / 90417, loss: standard 85.2M / 44.1M, shared 92.1M / 55.1M, staggered 66.9M / 41.0M; slowest request 280 ms.

## Limits and not checked

- Thinnest margin: 0.87 s of 1 s for 50 carried-out plans, all-different fleet, load 10.
- Rule 4 rests on bounded searches (see P6).
- Times were not taken on a quiet machine; a slower or busier one has less margin.
- Internal targets that are not in the spec (15 ms under the lock, 100 ms past read, 1.5 GiB) were not re-measured one by one.
- No largest-size quarters on unseen seeds in this pass; no baseline comparison for staggered.
- Cosmetic: a row with many long top-level names gets very tall.
