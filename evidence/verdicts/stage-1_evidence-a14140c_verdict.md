# Verdict: stage-1 at a14140cb1e92460afed480542c149a344bf3d9f4 — ACCEPTED

The difference from b1168e721eaa1947669b19316c53dfe624bd48c5 is in internal/planner only (4 files). Image gk-exposure:a14140c
built with --no-cache from a `git archive` copy; harness on a clean clone at this revision. `go test ./...` passes (bench.txt).

## Harness
host `s1-05`, isolated `s1-final-2` (and an earlier isolated run, `s1-06`), all on a14140c: `stage 1: pass`, 8/8, `stage 2: fail` (probe, expected),
`claimed stage: 1 on the shipped checks`. /home/vscode/factory/band-work/checks/{s1-05,s1-final-2}/report.json
(checks/s1-final is the isolated run of b1168e7).

## Requirements (R1-R116 and D4-D7, numbering in ../requirements.md): all proven
A = this folder (run on a14140c). B = ../evidence-b1168e7 (run on b1168e7; no plan code involved).

| Requirements | Evidence |
|---|---|
| R1-R2, R8, R78-R91 (exposures, paging) | A/functional.txt, A/differential.txt |
| R3-R7, R92-R96 (plans) | A/plan-rules.txt, A/functional.txt, A/differential.txt, A/quarters.txt, A/planned-after-restart.txt |
| R9-R11 (build, PORT, RUN.md, no network) | harness s1-final-2 on a14140c; A/code-read.txt |
| R12-R14 (start, 1 s, 10 s) | A/limits-*.txt, A/plans-*.txt |
| R15-R16 (kill mid-write) | A/restart-transfer.txt; kill during import and reset, stalled bodies: B/durability.txt (b1168e7) |
| R17-R77 (days, versions, contract, order, reset, callers, feed, scans) | A/functional.txt, A/differential.txt |
| R97-R98 (summary, risk) | A/functional.txt, A/differential.txt |
| R99 (beats starting policy) | A/quarters.txt (4 quarters); B/quarters-b1168e7.txt (11, b1168e7) |
| R100-R108, R115-R116 (retries, concurrency) | A/functional.txt, A/differential.txt |
| R109-R114 (export/import, previous revision's documents) | A/restart-transfer.txt |

## Plan rules (A/plan-rules.txt)
9,486 plans on 30 random states checked against rules 3 and 4 by the second implementation: 600 alone, 8,886 with other
plans waiting (4,407 of them show the hurried path). 0 faults, 0 repairs in the service log.

## Quarters (A/quarters.txt)
default 1-3 and largest 1: audit passes; losses 32209421, 29836709, 30092550, 104844393 — identical to b1168e7,
so the full plan decides as before. Starting policy: 71929400, 71666129, 79355806, 237703958.

## Measured limits (2 CPUs, 3 GiB; 4-core host, load 7-11, so upper bounds)
| | spread, 54,000 scans (36k open) | one package (154k open) |
|---|---|---|
| single request, max | 88 ms (plan) | 108 ms (plan) |
| 50 in flight, mixed, max | 359 ms | 424 ms |
| 50 plans at once, new client each, max | 565 ms (another run 479) | 802 ms (another run 426) |
| 50 plans in flight, warm clients: max / most plans made | 98 ms / 39 | 199 ms / 47 |
| import | 4.6 s | 1.5 s |
| restart after SIGKILL | 5.1 s | 1.8 s |
| memory peak seen | 368 MiB | 69 MiB |
Plans that arrive out of day order are refused 409 stale_time, so never all 50 are computed.
Planner alone, worst inputs, one core: full <= 63.4 ms (budget 100), hurried <= 3.2 ms (budget 4).
Export of 30 MB, curl, 50 at once: 1.19 s in one run, 0.23 s in the next (first byte 0.16 s; 0.41 and 0.55 s on
b1168e7, same export code). One export: 0.02 s. The long case is moving 1.5 GB at once on a loaded host.

## Known and accepted
- 4 or more stalled POST /_test/import bodies can delay another import up to 30 s. Hostile clients only.
- While other plans wait, a plan is the starting policy's: under such load R99's gain does not apply to those plans.

## Not checked
- Power loss (only SIGKILL), a full disk, timing on a quiet machine.
- 54,000 open exposures in the spread shape (36k spread and 154k on one package were run).
- Stage 2 and later.
