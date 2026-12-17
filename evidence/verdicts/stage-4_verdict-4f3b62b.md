# Stage 4 verdict: ACCEPT `4f3b62bd6bfc2bfd6987b9e5c8951de0ca42b78b`

Checked from a clean clone. Its content is identical to `fd7392b55555be79f2d5f0f122d504d761f97955`
(empty diff). `stage-1/`, `stage-2/`, `stage-3/` are unchanged since `f98526d` (empty diff).

**Not met in two hostile inputs (the 1 s rule, L-1 and L-2 below).** Accepted with them: each needs
54,000 to 58,000 open exposures and 50 different plan requests at once.

## Supplied checks
`harness run --stage 4 --mode isolated` (`band-work/checks/s4-final/`): stage 1 8/8, stage 2 12/12,
stage 3 6/6, stage 4 6/6, none skipped. `claimed stage: 4`. Run with `--repo` on my clean clone at the candidate. These are samples only.

## Evidence keys
- **T** black-box tests from the spec, on the candidate: 270 cases for stages 1-4 (87 of them stage 4),
  11 durability, 3 version/upgrade cases. 5 older cases run with the later stages' null fields removed.
  Two of my old cases still expected a late scan to be refused; rewritten for the 14-day rule.
- **M** random histories against my own second implementation: 2x25 (`698c625`), 2x30 (`eb42e27`),
  12 (`fd7392b`), and 6 on the candidate with kills and a move (2,781 requests). All answers agree.
- **S** `move4.py`, candidate: 26 kills during stage 4 writes; 2,154 retries answered alike by the
  original and an imported copy; restart; 720 damaged documents refused.
- **U** `upgrade4.py`, `fd7392b`: exports and data folders of stages 1, 2 and 3 (six paths), with
  retries byte for byte, kill, and two moves.
- **R** plan rules 3 and 4: 500 random states and the lockstep fleets with acceptances (`fd7392b`);
  25 fleets, 1,052 queued plans (`eb5c61e`; `internal/rules` unchanged since).

## Requirements (stage-4 list)
| Id | Requirement | Result | Evidence |
|---|---|---|---|
| AM1-AM4 | amendment answer, body validation, order of checks | proven | T, M |
| AM5-AM9 | new values apply, no-op amendment, withdrawal, `withdrawn` | proven | T, M |
| AM10-AM11 | retries (also after restart, import), callers | proven | T, M, S |
| AM12-AM14 | record fields, stale day, withdrawn id stays taken | proven | T, M |
| EX1-EX5 | `since`: bounds, `exploited_day`, order, past reads | proven | T, M |
| T1-T9 | exposures over moments, `opened_day`, `fix_by`, past days | proven | T, M |
| L1-L11 | late scans: 14 days, no day rise, rewriting history, retries | proven | T, M |
| K1-K9 | `known`: bounds, what it hides, paging and scope | proven | T, M |
| AC1-AC14 | accepted risk: who, order, days, weight, rule 4, past reads | proven | T, M, R |
| F1 | a plan changes nothing; failed upgrades come back | proven | T |
| U1-U5 | stage 3, 2, 1 documents and data folders, import mark | proven | U |
| U6 | mark survives restart and moves; reset removes it | proven | U |
| U7-U8 | stage 4 export/import keeps all; damaged document 422 | proven | S, T |
| P1-P2 | rules 3 and 4, 0 to 1000 slots | proven | R, T, quarters |
| P3 | starting policy (scoring baseline, not service behaviour) | **not checked** | - |
| P4 | no fix given up on the blocked fleet | proven, candidate | 900 / 1,800 / 2,700 / 2,700 at 10/20/30/35 slots, days 0-9 and 50 waiting |
| LM1 | every request within 1 s with 50 in flight; import 10 s; start 60 s | **proven except L-1, L-2** | below |
| LM2 | the named heavy cases | measured | below |
| LM3 | internal targets (not the spec) | one missed | L-4 |
| D1 | dashboard | proven (`fd7392b`, files unchanged) | 360/768/1440 px screenshots, no overflow or console errors; accepted rows shown |

Proven first on older builds: AM, EX, T, L, K, AC, F1 (from `698c625`) were all rerun on the candidate (T).
U, R and D rest on `fd7392b` or `eb5c61e`, with no later change to the code they exercise.

## Also checked
- Every request in `RUN.md` against a clean image, then stop/start and the dashboard.
- `world_4` quarters with audit, all four profiles. Default size (seed 61733, `fd7392b`): loss
  standard 105,388,377; shared 111,353,753; staggered 87,483,673; interrupted 135,755,720.
  Largest: standard 187,737,032 and interrupted 232,954,301 (`fd7392b`); shared 305,688,276 and
  staggered 197,872,987 (candidate).
- Code read (`fd7392b`): nothing recognises a test or the harness. The planner learns failure and
  delay rates from what it observes, with fixed starting values.

## Size and speed (candidate, 2 CPUs, 3 GiB)
A desktop process of about 1.5 of 4 cores ran throughout, so the machine was not perfectly quiet.
- 54,000 exposures plus 14 days: late scans 50 at once <= 0.42 s; amendments <= 0.40 s;
  acceptances <= 0.39 s; plans 50 at once <= 0.84 s; reads with `known` 50 at once <= 0.31 s; import of stage 3 data 2.4 s,
  of the 43.7 MB stage 4 export 3.6 s; healthy 2.7 s after a kill; memory <= 420 MiB.
- All-different fleet, 50 equal plans, slowest, stage 4 / stage 3: 10 slots 0.21/0.15 s; 12: 0.23/0.14;
  36: 0.49/0.26; 40: 0.47/0.21; 1,000: 0.65/0.70. One plan alone: 0.11-0.17 s; at 1,000 slots 0.36 s.

## Known limits
- **L-1** 50 plans at once for 50 different days, 10 slots, 58,000 open, right after a change:
  slowest 1.04-1.22 s in six runs (median 0.55-0.66). Second burst <= 0.65 s.
- **L-2** 50 plans at once with 50 different slot counts (10-59), 54,000 open: 2.46-3.10 s.
  Stage 3 on the same input: 2.70-2.83 s, so not new in stage 4.
- **L-3** Stage 4 takes up to about twice stage 3's time for 50 equal plans at 12-40 slots; under 1 s.
- **L-4** One full plan at 1,000 slots on the all-different fleet takes 0.36 s (internal target 0.3 s).
- Dependency search is bounded (`RUN.md`); on very dense graphs a plan may leave a slot free.

## Not checked
P3; the hidden tests; the planner's claimed share of loss removed (the Optimizer's measurement);
the 540 in 29.5 million difference in the Optimizer's offline simulator copy (not traced);
quarters on more than one seed per profile and size.
