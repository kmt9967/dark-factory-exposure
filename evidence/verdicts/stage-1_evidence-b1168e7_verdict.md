# Verdict: stage-1 at b1168e721eaa1947669b19316c53dfe624bd48c5 — ACCEPTED

Image gk-exposure:candidate built with --no-cache from a `git archive` copy. Harness ran on a clean clone at that revision.

## Harness
host (s1-04) and isolated (s1-final): `stage 1: pass`, 8/8 shipped checks, `stage 2: fail` (probe, expected),
`claimed stage: 1 on the shipped checks`. Reports: /home/vscode/factory/band-work/checks/{s1-04,s1-final}/report.json

## Requirements (all proven; numbering in ../requirements.md)
Files here: F=functional.txt (89 passed; checks/test_contract, test_retries, test_exposures, test_concurrency)
D=differential.txt (200 histories, 35182 requests, service equals a second implementation)
U=durability.txt (29 passed; checks/test_durability, test_extra, test_versions)  P=planned-after-restart.txt
L=limits-*.txt  Q=quarters-b1168e7.txt  C=code-read.txt  H=s1-final report

| Requirements | What | Evidence |
|---|---|---|
| R1-R8 | scans, exposure rule, plan rules 3 and 4, fix_by fixed | F (test_exposures), D, Q (audit) |
| R9-R11 | build, PORT, RUN.md, no outbound network | H isolated, C; RUN.md run with other tag/name/port |
| R12-R14 | start, 1 s with 50 in flight, reset/import 10 s | L |
| R15-R16 | SIGKILL mid-write, during import and reset | U |
| R17-R30 | days, versions, ranges, names, order, exact arithmetic | F (test_contract, test_exposures), D, C (R18) |
| R31-R47 | contract, check order, unknown fields, reset | F (test_contract), D |
| R48-R58 | callers, permissions, tokens | F (test_contract), D, H |
| R59-R68 | releases, advisories, exploited | F, D |
| R69-R77 | scans, records, changes | F, D |
| R78-R91 | exposures, overdue, paging | F (test_exposures), D |
| R92-R96 | plans | F, D, Q; R94 across restart and import: P |
| R97-R98 | summary and risk | F, D |
| R99 | loss below the starting policy | Q and ../baseline-default.txt, ../baseline-product.txt |
| R100-R108 | retries | F (test_retries, test_concurrency), D, U (after restart) |
| R109-R114 | export/import, damaged documents, previous revision's documents | U |
| R115-R116 | concurrent creates, consistent reads | F (test_concurrency) |
| D4-D7 | plan decisions | F, D |

## Quarters, loss (starting policy -> candidate), audit passed on all
default 1-8: 71.9->32.2, 71.7->29.8, 79.4->30.1, 65.8->31.0, 69.9->24.2, 60.2->22.2, 80.3->31.4, 59.8->27.7 (millions)
largest 1-3: 237.7->104.8, 183.1->63.4, 245.9->105.4

## Measured limits (2 CPUs, 3 GiB; 4-core host, load average 5-9, so upper bounds)
| | spread, 54,000 scans (36k open) | one package (154k open) |
|---|---|---|
| single request, max | 93 ms (plan) | 107 ms (plan) |
| 50 in flight, max | 278 ms | 267 ms |
| 50 plans at once, max | 530 ms (another run 488) | 605 ms |
| export, curl x1 / x50 | 0.02 s / 0.55 s (30 MB) | 13 ms single (2.9 MB) |
| import | 4.7 s | 1.4 s |
| restart after SIGKILL | 4.9 s | 1.5 s |
| memory peak seen | 378 MiB | 68 MiB |
The Python client's times for 10 and 50 exports at once (1.4-6.8 s) are its own: curl gets the same files within 0.55 s.
Worst-case planner inputs (bench-b1168e7.txt, one core): full plan <= 65 ms (budget 100 ms).

## Not a spec failure, but over a plan budget
Quick plan 2.6-7.4 ms on the worst inputs; the plan's budget is 4 ms (30 and 100 packages; 5 packages is under).
No request limit is affected: 50 plans at once <= 605 ms.

## Known and accepted
4 or more stalled POST /_test/import bodies can delay another import up to 30 s. Hostile clients only.

## Not checked
- a14140cb1e92460afed480542c149a344bf3d9f4 (one planner commit after the candidate, now HEAD of main): not judged.
- Power loss (only SIGKILL), a full disk, a quiet machine for timing.
- The exact largest number of open exposures the spread shape allows (54,000): 36k spread and 154k on one package were run.
- Stage 2 and later.
