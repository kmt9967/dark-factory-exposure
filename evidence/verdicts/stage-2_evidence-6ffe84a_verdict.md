# Stage 2 verdict: ACCEPTED

Revision `6ffe84ad502b0701abd4c98aa569c8638120ba47`, built from a clean clone.
Requirement numbers are those of `../requirements.md`. Paths are relative to this folder;
checks are in `../checks/`.

## Harness (`s2-final`, `--mode isolated`, nothing else running)
    stage 1: pass   (8 of 8)
    stage 2: pass   (12 of 12)
    stage 3: fail   (expected)
    highest contiguous stage: 2
    claimed stage: 2 on the shipped checks
Report: `/home/vscode/factory/band-work/checks/s2-final/report.json`. The harness says itself
that it holds only part of the tests used for judging.

## Requirements

| Requirements | Result | Proof (revision 6ffe84a unless stated) |
|---|---|---|
| Stage 1, as changed by stage 2 (R2, R4, R5, R7, R22-R26, R73) | proven | `functional.txt` 131 passed; `differential.txt` 80 random histories agree with my model |
| S1-S10 ecosystems and the query | proven | `functional.txt`, `differential.txt` |
| V1-V17 versions and spellings | proven | `order-probe.txt` 18,166 answers, 0 differ; 630,650 direct pairs, 0 differ (48dc3aa, version code unchanged since); `functional.txt` |
| P1-P6 slots, and rules 3 and 4 | proven | `plan-rules.txt` 2,978 plans (300 joined a full plan); `quickburst.txt` 1,300 plans made while others waited; `rulecheck-*.txt` on 180,000 open; same plan after import and restart, `plan-same.txt` |
| Y1-Y9 yanks, F1-F7 freezes | proven | `functional.txt`, `differential.txt`, `durability.txt` |
| U1-U4 upgrade from stage 1 (a14140c) | proven | `upgrade-*.txt` 10,273 old POSTs replayed byte for byte, rest of each quarter audited; 30 MB stage 1 state imported in 3.5 s (d274241, import logic unchanged) |
| U5-U6 restart, export, import | proven | `durability.txt` 12 passed; `burst-state*.txt` kills inside bursts, export inside a burst, 50 simultaneous retries, plans with 0, 1, 1,000 and 7,578 upgrades, all byte for byte |
| D1-D12 dashboard | proven in Chromium | `../evidence-0f1cced/dashboard.txt` 0 findings, screenshots viewed (files unchanged since 0f1cced) |
| D13 fleet within 1 s | proven | 0.19-0.33 s with 180,000 open (`../evidence-d274241/dash180-*.txt`); 0.16 s in `limits-heavy.txt` |
| L1 limits, 2 CPUs and 3 GiB | proven | below |
| L2 internal plan targets (100 ms, 4 ms) | not proven | not in the specification; one full plan alone took 47-80 ms; `Quick` not timed by me |
| Nothing recognises a test | no sign | code read of each revision and search for harness names |

Failed: none.

## Limits measured (load 4.6-8 on 4 cores)
- 50 plans in flight on the worst input (7,578 upgrades, 1.9 MB answers): 0.14 s spaced, 0.16 s
  at once with `curl` (was 1.50 s on a8f56dd). My Python client showed up to 983 ms on the same
  input: that is the client parsing the answers in one process.
- 54,000 extra scans, 36,000 open, longest names: every request under 1 s with 50 in flight,
  worst a 50-plan burst 0.54 s. Export 36 MB 0.12 s, 50 exports at once 0.47 s, import 3.1 s,
  start after a kill 3.2 s, peak seen 175 MB.
- World quarters (seeds Optimizer never saw): `quarters*.txt` all pass the audit.

## Not checked
- A disk slower than this one, or other heavy writing: a write then holds every change behind it.
- Data written by 6ffe84a in an older build: going back does not work (not a requirement).
- Browsers other than Chromium.
- Names that need escaping in JSON: the specification's patterns allow none.

## Dashboard, as a demanding customer
Nothing I would reject. Exploited and overdue lead, the states differ by shape and word as well
as colour, stale figures are marked after a failed read. At 360 px fifty cards make a long page.
