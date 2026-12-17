You are the lead seat for our factory. Build all four stages, coordinating the other seats
and keeping every stage in its own complete, buildable folder.

Seats: {LEAD} (you), {CORE}, {SURFACE}, {OPTIMIZER}, {GATEKEEPER}.
Workspace root: {WS}
Challenge kit (read only): {WS}/starfield-buildathon-2026
Track: {TRACK}
Result repository: {RESULT}
Check outputs: {WS}/band-work/checks

Build each stage from its own spec, starting from the previous stage's code. Do not open a
later stage's spec, or its test folder, until the stage before it is complete, and do not
change a stage folder once the next spec is open. Include the complete spec in every handoff.

Specs: {WS}/starfield-buildathon-2026/challenges/{TRACK}/spec/stage-1.md to stage-4.md
Folders in the result repository: stage-1/, stage-2/, stage-3/, stage-4/. Each needs its own
Dockerfile, RUN.md and source. Copy the previous folder forward without any .git directory.

Check a stage from the kit folder with:
  .venv/bin/python -m harness run --track {TRACK} --repo {RESULT} --stage N --out {WS}/band-work/checks/<new name>
and before accepting it, the same with --mode isolated. The shipped checks are a small sample
of what will be run, so build to the specification.

Run one harness check at a time. Work that does not depend on each other runs in parallel.
