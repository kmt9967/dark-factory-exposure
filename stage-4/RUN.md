# Running the Exposure service (stage 4)

The service keeps track of which deployments run a vulnerable package version, when each has
to be fixed, and which upgrades go out in which maintenance window. It is one binary with an
operations dashboard built in.

Needs Docker. Run from this folder (`stage-4/`).

## Build and start

```sh
docker build -t exposure:stage-4 .
docker run -d --name exposure --cpus 2 --memory 3g -p 8080:8080 -e PORT=8080 exposure:stage-4
curl --retry 20 --retry-delay 1 --retry-all-errors -s http://localhost:8080/health
```

The last line prints `{"status":"ok"}`. Building pulls the pinned Go image if it is missing;
the running service needs no network.

## Fill it with a small fleet

A new service knows no caller. A reset sets up teams, deployments and tokens (it replaces all
data). Then the feed publishes releases and advisories, and the scanner reports what runs.
Here `api` 1.0.0 works only with a `libz` older than 1.5.0, which is the version that fixes it.

```sh
curl -s -X POST http://localhost:8080/_test/reset -d '{
  "teams": [{"team_id": "payments", "token": "payments-token"}],
  "deployments": [{"deployment_id": "checkout", "team_id": "payments", "criticality": 3, "windows": [0, 3]}],
  "feed_token": "feed-token", "scanner_token": "scanner-token", "ops_token": "ops-token"}'

post() {  # post <token> <path> <idempotency key> <body>
  curl -s -X POST "http://localhost:8080$2" -H "Authorization: Bearer $1" \
    -H "Idempotency-Key: $3" -d "$4"; echo
}
post feed-token /releases r1 '{"package": "libz", "version": "1.4.2", "day": 0}'
post feed-token /releases r2 '{"package": "libz", "version": "1.5.0", "day": 0}'
post feed-token /releases r3 '{"ecosystem": "heron", "package": "httpcore", "version": "2.0rc1", "day": 0}'
post feed-token /releases r4 '{"package": "api", "version": "1.0.0", "day": 0,
  "requires": [{"package": "libz", "range": {"introduced": null, "fixed": "1.5.0"}}]}'
post feed-token /releases r5 '{"package": "api", "version": "2.0.0", "day": 0,
  "requires": [{"package": "libz", "range": {"introduced": "1.5.0", "fixed": null}}]}'
post feed-token /advisories a1 '{"advisory_id": "ADV-1", "package": "libz",
  "ranges": [{"introduced": "1.0.0", "fixed": "1.5.0"}], "severity": 80, "likelihood": 500, "day": 0}'
post feed-token /advisories a2 '{"advisory_id": "ADV-2", "ecosystem": "heron", "package": "httpcore",
  "ranges": [{"introduced": null, "fixed": "2.0"}], "severity": 40, "likelihood": 100, "day": 0}'
post scanner-token /deployments/checkout/scans s1 '{"day": 0, "packages": [
  {"package": "libz", "version": "1.4.2"},
  {"package": "api", "version": "1.0.0"},
  {"ecosystem": "heron", "package": "httpcore", "version": "2.0rc1"}]}'

curl -s http://localhost:8080/summary -H "Authorization: Bearer ops-token"
```

The reset answers `204` with no body; each `post` and the summary print JSON.

## Plan the upgrades

```sh
curl -s http://localhost:8080/exposures -H "Authorization: Bearer ops-token"; echo
post ops-token /plans p1 '{"day": 0, "slots": 2}'
curl -s "http://localhost:8080/summary?as_of=0" -H "Authorization: Bearer ops-token"; echo
```

The exposure of `libz` says `"via": ["api"]`: `api` is what brings it in. Moving `libz` alone
would break `api`, so the plan moves both, or with one slot neither. `as_of` reads the fleet as
it stood on an earlier day.

## Accept a risk, revise an advisory, read what was known

Go on in the same shell. A team or ops accepts the risk of an open exposure until a day; the
feed amends or withdraws an advisory, and may report an exploit that began earlier (`since`).

```sh
post payments-token /acceptances k1 '{"deployment_id": "checkout", "advisory_id": "ADV-2", "until": 10, "day": 1}'
post feed-token /advisories/ADV-1/amendments m1 '{"day": 2, "severity": 95}'
post feed-token /advisories/ADV-2/exploited e1 '{"day": 2, "since": 1}'
curl -s http://localhost:8080/exposures -H "Authorization: Bearer ops-token"; echo
curl -s "http://localhost:8080/summary?as_of=1&known=1" -H "Authorization: Bearer ops-token"; echo
post feed-token /advisories/ADV-1/withdrawal w1 '{"day": 3}'
curl -s http://localhost:8080/summary -H "Authorization: Bearer ops-token"; echo
```

An accepted exposure stays in the list and in the open count, with `accepted_until`; until that
day is over it is not overdue, adds no risk, and no plan has to close it. `as_of=1` reads day 1
with everything learnt since; adding `known=1` reads it as it looked at the end of day 1. A
scanner may also report late, up to 14 days behind the newest day the service has seen.

## Dashboard

Open <http://localhost:8080/dashboard>, type the ops token (`ops-token` above) and select
**Open**. It shows the day, the open exposures, how many are overdue or being exploited, the
risk today and the list itself, which can be narrowed to one ecosystem. A row whose risk has
been accepted says until which day. **Refresh** reads again.

The page needs no other host. The token stays in the page's memory: reloading forgets it.

## Stop, start again, remove

```sh
docker stop exposure     # finishes the requests in flight and closes the journal
docker start exposure    # same data as before
docker rm -f exposure    # removes the container and its data
```

The data lives in `/data` inside the container. It survives `docker stop`, `docker kill` and
`docker start`, and is gone once the container is removed.

## Settings

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `8080` | port the service listens on, on all addresses; publish the same one with `-p` |
| `DATA_DIR` | `/data` | folder of the journal |

The `/_test/` endpoints need no token: reset, export and import let anyone who can reach the
port replace or read everything, so publish the port only where that is acceptable.

`POST /_test/import` also takes an export of an earlier stage. Such data says nothing about what
was known on which day, so afterwards a scan dated before its newest day is refused, and `known`
must be at least that day.

## The bound on the search

Upgrades that only work together are found by search. It is bounded in steps, never in time,
so the same data gives the same plan on any machine: 20,000 steps for one search and 200,000
for all the searches on one deployment, a step being one package's releases checked against
those of one package linked to it. No deployment uses up another's share. Ordinary requirement
graphs, chains and cycles stay far below the bounds. On dense ones (tens of packages that all
require one another) a search can reach them; the exposure is then passed over. The plan still
keeps every requirement and its slots, but may leave a slot free that a large set could have
used.

When many plans are waiting, `rules.Quick` makes a cheaper one: it keeps the same rules, but
goes through the packages once by weight and takes any set that will do, not the smallest.

## Tests

From this folder, without a local Go installation:

```sh
docker run --rm -v "$PWD":/src -w /src golang:1.25 go test ./...
```

## Layout

| Folder | What |
|---|---|
| `cmd/server` | process: port, data folder, clean stop |
| `internal/api` | routes, bearer token, body limits |
| `internal/wire` | strict decoding of requests, shapes of answers |
| `internal/dashboard` | the operations dashboard: HTML, CSS and script, embedded in the binary |
| `internal/core` | state, rules, order of checks, retries, journal, export and import |
| `internal/planner` | which upgrades go on a plan |
| `internal/rules` | what a plan may do (slots, requirements, no slot wasted) and the starting policy |
| `internal/version` | the four ecosystems' versions: parsing, order and ranges |
