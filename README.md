# Exposure, built by a dark factory

**Five AI seats in one BAND room built this service from one message.** An entry for the Dark Factory Hackathon on Starfield Labs, track `exposure`, by team Teqprotech.

Exposure tells a company which of its running software is open to a published security problem, what is overdue, and which upgrades to make today with the few maintenance slots it has. The seats planned, wrote, tested, rejected and accepted all four versions of it in 11 hours and 18 minutes. Nobody wrote to the room in between.

![The stage 4 dashboard on day 60 of a simulated quarter](docs/dashboard.jpg)

| | |
|---|---|
| Video, 3 min 10 s | https://youtu.be/hNE3gGnft5c |
| Presentation | [docs/presentation.pdf](docs/presentation.pdf) |
| How the factory works, what it cost, how to run it on your own problem | [FACTORY.md](FACTORY.md) |
| The seats' standing instructions | [mandates/](mandates) |
| Every message of the run | [room.json](room.json) |
| Models and tokens | [usage.json](usage.json) |
| Gatekeeper's verdicts and our own measurements | [evidence/](evidence) |

## Results

| Stage | What it adds | Accepted commit | Time | Shipped checks | Loss removed |
|---|---|---|---|---|---|
| [1](stage-1) | Deployments, advisories, scans, a daily plan | `a14140c` | 3 h 17 min | 8 of 8 | 57.5% |
| [2](stage-2) | Four package ecosystems, shared slots, the dashboard | `6ffe84a` | 3 h 22 min | 12 of 12 | 63.4% |
| [3](stage-3) | Requirements between packages, reading the past | `f98526d` | 2 h 40 min | 6 of 6 | 76.5% |
| [4](stage-4) | Amended advisories, late scans, accepted risk, failed upgrades | `4f3b62b` | 1 h 58 min | 6 of 6 | 75.0% |

- **Time** runs from one acceptance to the next.
- **Shipped checks** were run again after the run, from a fresh clone on a GitHub runner, in host mode and in isolated mode. Later stages also pass the checks of the earlier ones. These checks are only a sample of what the judges run.
- **Loss removed** is how far the plans bring a quarter's risk below the starting policy the specification describes (0%) towards no risk at all (100%, which no quarter allows). We measured it after the run on eight quarters per stage. We chose the seeds before the first try and no seat ever saw them. No rule was broken in any of the 32 quarters, and the slowest answer took 0.10 s. The seats' own measurements were close. The starting policy we compared with is the one the seats wrote from the specification, in `stage-4/internal/rules/starting.go`. The judges use their own. [The numbers and the script](evidence/measured).

## Run it

You need Docker.

```sh
cd stage-4
docker build -t exposure:stage-4 .
docker run -d --name exposure --cpus 2 --memory 3g -p 8080:8080 exposure:stage-4
```

[stage-4/RUN.md](stage-4/RUN.md) fills it with a small example fleet, makes a plan and opens the dashboard. Every stage folder is complete and has its own `RUN.md`.

## Known limits

The seats found and reported these themselves.

- Above about 54,000 open exposures, 50 different plan requests at the same moment can take longer than the 1 second the specification allows: up to 1.22 s for different days and up to 3.1 s for different slot counts. In everything else Gatekeeper tried on stage 4, the slowest answer took 0.84 s.
- On some artificial fleets the planner of stage 3 closes far fewer exposures than it could: 9 instead of 2,700 in the worst case. The seats found this after the stage 4 specification was open, so stage 3 had to stay as it was. Stage 4 fixes it.
- The search for upgrades that only work together is bounded. On very dense requirements a plan can leave a slot unused.
- In stage 1, four or more stalled imports can delay another one by up to 30 s, and many full exports at once can take slightly over 1 s.
- Nobody tested a power cut or a full disk, and every timing comes from a shared machine.

## How to read this repository

- `stage-1/` to `stage-4/` and their whole Git history come from the seats, unchanged. Each commit carries the name of the seat that made it.
- Everything else was added after the run: this file, `FACTORY.md`, the mandates and scripts the run used, the room, the token counts, the verdicts, our measurements and the scripts behind the video.

## Licence

MIT. See [LICENSE](LICENSE).
