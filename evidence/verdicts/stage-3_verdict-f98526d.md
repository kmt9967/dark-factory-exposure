# Stage 3 verdict: ACCEPT `f98526da7503c9e59218e279a830df9c42c2c102`

`f09b2c052a92583d6ec8e8e3df7e42ebf2adf2c5` is **REJECTED**: through the server on `limits3-doc.json` one plan alone took 3.45/1.93 s at 10 slots, 3.18/2.44 s at 40 and 3.30/2.37 s at 50 (limit 1 s). My earlier ACCEPT of it was wrong; all my bursts had asked for 1,000 slots.

Checked from a clean clone, container limited to 2 CPUs and 3 GiB. `git diff f09b2c0 f98526d` touches only `stage-3/internal/rules` and tests.
Harness `s3-final-2` (isolated): stages 1, 2, 3 pass, claimed stage 3; stage 4 fails as expected and was not looked into.
Report: `/home/vscode/factory/band-work/checks/s3-final-2/report.json`.

## Rerun on `f98526d`

| What the fix touches | Result |
|---|---|
| One plan, 1 to 1,000 slots, limits3-doc, groups, all different, worst input, 54,000-scan state | at most 0.26 s (at most 0.17 s below 100 slots) |
| 50 in flight at 10/12/36/40 slots, six states, sent in day order | at most 0.28 s |
| 50 in flight at 1,000 slots, seven states | at most 0.58 s |
| 50 requests with a fleet change between plans, 10/40/1,000 slots, four states | at most 0.59 s |
| First plan after a start, 30 packages each requiring ten | 213-253 ms |
| Rules 3 and 4, 13 large fleet shapes x 20 slot counts from 1 to 40 x 3 days | hold (closed-form judge for these shapes; it does object to a plan cut short) |
| Rules 3 and 4, 1,200 random changing states (6,048 plans) against my exact search | hold |
| 1,666 plans made in a queue, slots 1/3/6/12/40/1000 | hold |
| 40 random histories, 14,085 requests plus retries | all answers agree with my model |
| 52 targeted stage 3 tests | pass |
| Quarters, 3 profiles, seeds 61733 and 90417, kit's audit | pass; all six losses identical to `f09b2c0` (the new bound only ends searches that find nothing) |

## Carried over from `f09b2c0` (code unchanged)

| Rules | Proof |
|---|---|
| Earlier stages' requirements | 145 earlier black-box tests; harness stages 1 and 2 rerun above |
| Q1-Q11 `requires`, W1-W5 `via`, A1-A11 past reads | tests and random histories, rerun above |
| A12, L2 past reads 50 at once | at most 0.14 s; 54,000-scan state at most 0.85 s (`3ce69b9`) |
| U1-U6 upgrade from stages 2 and 1 | documents and data folders, 2,195 and 1,876 old POSTs replayed byte for byte, floor held |
| L1 import, restart, memory | 54,000-scan document 2.4-2.6 s, restart about 2 s, 351 MB |
| Dashboard | no overflow at 360/768/1440, no console errors, 0 findings |
| Test recognition | none found, including the new `bound.go` |

## Poor plans on one fleet: within the rules, worse than first reported

A 300-deployment, 30-package fleet (3 families of 10 that require each other, old releases 0.x), 35 slots, nothing scanned between days. 30 slots are enough to close all 2,700 advisory exposures.

| Day | 0 | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9 |
|---|---|---|---|---|---|---|---|---|---|---|
| Exposures the plan closes, of 2,700 | 2,694 | 2,691 | 1,725 | **9** | 2,688 | 2,700 | 2,697 | 1,797 | 894 | 1,785 |

The plan spends upgrades on moving packages from 0.x to 1.0.0, which closes nothing. One upgrade per package then blocks the family's fix, and on day 3 the plan uses all 35 slots while closing 9. Rules 3 and 4 hold on all ten days by the closed-form judge. Same numbers on `f09b2c0`. A later plan is not reliably better: day 3 is far worse than day 0.
Optimizer traced it to the planner's precautionary upgrades (their analysis; not verified by me, including that `rules.Quick` does not do it).
Reproduce: import `lock-d285-doc.json`, then `POST /plans {"day":N,"slots":35}` for N = 0..9.

## Limits and not checked

- 50 plans that each ask for a different number from 1 to 50: 1.78 s (over 1 s). 101-150: 0.86 s, 951-1,000: 0.80 s. Lead recorded this as a known limit.
- Rule 4 rests on bounded searches; it is proven on what I tried, not for every input.
- Times were taken at load 4-7 on a shared 4-core host, not a quiet machine.
- Under concurrent load plans take the cheaper path, so the same state can plan differently.
- Internal targets that are not in the spec (15 ms under the lock, 100 ms past read, 1.5 GiB) were not re-measured one by one.
- Cosmetic: a row with many long top-level names gets very tall.
