# The factory

Five seats in one BAND room. One person sends one message; the seats plan, build, check and accept the work among themselves. This file and `mandates/` are enough to stand the factory up again and point it at something else.

**Result of the submitted run:** all four stages of the `exposure` track accepted, 11 hours and 18 minutes from the only human message to the final report, about $138 of model use at list prices.

## The seats

| Seat | Harness, model, effort | Owns | Why it is its own seat |
|---|---|---|---|
| Lead | Claude Code, claude-opus-5-5, high | The plan, the interfaces between modules, every handoff, the decision to accept | Somebody has to say no to their own team. Lead writes no product code, so it has nothing to defend |
| Core Builder | Claude Code, claude-opus-5-5, high | Rules, state, durability, concurrency | Defects live where two rules meet. One mind holds all of them |
| Surface Builder | Claude Code, claude-sonnet-5-5, high | Everything a person or an operator touches: the interface, the container, the run instructions | Packaging comes first, so every other seat has something that runs |
| Optimizer | Claude Code, claude-opus-5-5, high | Decisions the specification can measure: a cost to lower, a schedule to improve | Better decisions need simulation and patience. A builder under time pressure skips both |
| Gatekeeper | Claude Code, claude-sonnet-5-5, high | A numbered list of requirements, its own tests, and a verdict on one named revision | It never sees the builders' tests as proof. It reads the same sentences and checks them its own way |

## How work moves

1. The dispatch names the workspace, the specification files and the order. It is the only human input.
2. Lead opens **one** specification, agrees the interface, and hands each builder the complete text with the files they own and the evidence to return. Gatekeeper gets the same text at the same time and writes its requirement list while the builders build.
3. Builders commit small steps under their own names and report a full revision with the commands they ran.
4. Gatekeeper checks that exact revision from a clean clone: the supplied checks in isolated mode, then its own. A finding carries the quoted rule, the smallest input that breaks it, and expected against actual.
5. Lead decides. A finding goes to the owner of the file. Acceptance freezes the folder, and only then is the next specification opened.

## Design choices, and what they cost

- **One seat owns a file at a time.** Two seats can then work side by side in one repository without branches or merges. The cost is waiting when one file is the bottleneck.
- **A checker who does not build.** In the submitted run it corrected Lead's reading of the retry rule, refused a stage 2 candidate that was too slow, and withdrew its own approval of stage 3 (see below). The cost is time: the last full check is the longest single step of a stage.
- **A seat for measured quality.** It compares every idea with the simplest legal policy on cases it never tuned on. In practice it also kept polishing after everybody else was finished, so its mandate now says when to stop.
- **Two sizes of model.** The seats that plan, hold the rules and search for better decisions run the larger one. The interface and the checking run the smaller one.
- **Rules in the machine, not only in the prompt.** Seats run without permission prompts, because nobody is there to answer them. Instead the machine allows the workspace and refuses the rest: no push, no account commands, no web, no reading of credentials, no edits to the challenge kit.

## A bad result the factory caught

On 16 December at 22:13 UTC Gatekeeper accepted stage 3. Seconds later Core Builder told it not to ship: on the largest data, a plan with few slots took 2 to 3 seconds, and the limit is 1. Lead had already withdrawn that version for the same reason, and the messages had crossed.

Gatekeeper did not take anybody's word for it. It measured the version again through the server, saw 3.45 seconds, and wrote in the room: "I withdraw my ACCEPT". It also said why it had missed the fault: every one of its load tests had asked for 1,000 slots, and a user with few slots would be the normal case. Surface Builder's fix brought one plan to 0.26 seconds at most, and 34 minutes later the new version was accepted with tests for few slots.

Both verdicts are in `evidence/verdicts/`, the wrong one too.

What else review changed:

| Stage | Found | Changed |
|---|---|---|
| 1 | Gatekeeper: Lead had read a rule about repeated requests wrongly | The rule in the plan and the code, before acceptance |
| 1 | Gatekeeper: one stalled upload could block all later ones | Fixed, with a stated limit |
| 2 | Gatekeeper: 50 large plans at once took 1.5 s | Refused. Two causes repaired, 0.16 s afterwards |
| 3 | Gatekeeper: on large fleets a plan left usable slots empty | One shared search limit became a limit for each deployment |
| 4 | Core Builder: its own message "all tests pass" was wrong, because the script had tested another folder | Corrected in the room within minutes. Lead asked whether earlier results were affected |
| 4 | Lead: a late repair for speed brought no gain | Taken out again |

## What practice runs changed

We ran the whole factory before the submitted run and read every message. No code, note or memory was carried over, only these changes to the mandates:

| What went wrong in practice | What the mandates say now |
|---|---|
| The team waited 18 minutes for one more experiment | Improvement has an end: when the builders freeze, the best safe version is committed |
| A planner worked on ordinary data and took 138 seconds on tangled data, found late | Every limit goes into the first handoff with the largest input allowed, and the first version must show a fixed upper bound |
| Gatekeeper spent 80 minutes proving a revision that was no longer the candidate | One named candidate at a time, confirmed before the long checks, and messages read again before a verdict |
| Rounds were spent on inputs built only to break the product | A broken rule on a likely input blocks. A slow result on a hostile input gets one repair and is then written down |

## The attempts before this one

Besides the practice run, two runs with the final mandates were started and lost. Neither is submitted, and nothing from them was carried over: each start used a new room, an empty repository, empty memory and a machine cleared of the old work. The mandates did not change between them.

| Attempt | How far it got | Why it ended |
|---|---|---|
| 1 | Stage 1 accepted, stage 2 begun | The cloud machine stopped itself. Codespaces ends a session after 12 hours, and practice had used most of them. Our planning mistake |
| 2 | Stage 1 not yet accepted | The laptop whose browser kept the machine awake ran out of battery |

Afterwards we restarted the machine on attempt 2 without writing to the room, and the seats went on by themselves. A stopped machine therefore costs time, not the run.

## When something fails

- **A seat is silent for ten minutes:** Lead asks once, then gives the work to another seat and says so.
- **The same finding fails three times:** Lead changes something, such as the owner, the design or the size of the step.
- **A check fails because the machine is busy:** it counts as neither pass nor fail, and is measured again on a quiet machine.
- **Nothing more can be done:** Lead writes down the blocker and the evidence as the result. Nobody asks a human.

## What it used

| | |
|---|---|
| Time from dispatch to final report | 11 h 18 min, 16 December 2026 13:28 UTC to 17 December 00:46 UTC |
| Time per stage | 3 h 17 min, 3 h 22 min, 2 h 40 min, 1 h 58 min |
| Messages in the room | 255: one from us, 254 between the seats |
| Commits | 96. Core Builder, Surface Builder and Optimizer wrote the code; three are copies Lead made to open a stage |
| Tokens | 2.5 million written, 9.5 million put in the cache, 437 million read back from it. [usage.json](usage.json) has them per model |
| Cost | Nothing on top of an existing Claude subscription. At the challenge kit's own price table the tokens are worth about $138: $90 for claude-opus-5-5 and $48 for claude-sonnet-5-5 |
| Machine | One GitHub Codespace with 4 cores and 16 GB, inside the free allowance |

The kit's `harness usage` command stopped on two of the five session logs, because they contain a rare line-break character inside a message. We ran the unchanged command on a copy of the logs with that one character written as an escape code. The records are otherwise the same.

## Stand it up yourself

On Ubuntu 24.04 with Docker, or in a Codespace:

1. Run `scripts/bootstrap.sh`. It installs the challenge kit, BAND and Claude Code.
2. Sign in to BAND and to Claude Code yourself. No script here touches credentials.
3. Run `python3 scripts/create_seats.py --owner <your BAND handle>`. It creates one seat per file in `mandates/`.
4. Run `bash scripts/fresh.sh <track>`. It moves old work aside and starts with an empty repository and empty memory.
5. Create a room with Lead as its only agent, fill in `dispatch/dispatch-template.md` (`scripts/fill_dispatch.sh` does it) and send it once. Lead adds the others.

For another problem, change only the paths and the specification names in the dispatch. No mandate names this challenge, its product, its endpoints or its data. `scripts/check_mandates.py` compares the mandates with the challenge's specifications and fails if its words appear in them.

## What is ours and what is not

- The mandates and scripts were written before the run, and this file was finished after it, all with the help of Claude, an AI assistant, which also prepared the machine and sent the dispatch on our behalf. It wrote none of the code in `stage-1/` to `stage-4/` and sent nothing to the room between the dispatch and the final report.
- The code in the stage folders was written by the five seats in the room in `room.json`.
- Nothing else was reused. The service has no dependencies outside Go's standard library.
- After the run Claude also packaged this repository, measured the planner again and made the video.
