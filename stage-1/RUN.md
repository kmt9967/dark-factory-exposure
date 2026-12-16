# Running the Exposure service (stage 1)

Needs Docker. Run from this folder (`stage-1/`).

## Build and start

```sh
docker build -t exposure:stage-1 .
docker run -d --name exposure --cpus 2 --memory 3g -p 8080:8080 -e PORT=8080 exposure:stage-1
curl --retry 20 --retry-delay 1 --retry-all-errors -s http://localhost:8080/health
```

The last line prints `{"status":"ok"}`. Building pulls the pinned Go image if it is missing;
the running service needs no network.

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

## First calls

A new service knows no caller. Set up teams, deployments and tokens with a reset (it
replaces all data), then call with a token.

```sh
curl -s -X POST http://localhost:8080/_test/reset -d '{
  "teams": [{"team_id": "t1", "token": "team-1-token"}],
  "deployments": [{"deployment_id": "d1", "team_id": "t1", "criticality": 3, "windows": [0, 3]}],
  "feed_token": "feed-token", "scanner_token": "scanner-token", "ops_token": "ops-token"}'

curl -s -X POST http://localhost:8080/releases \
  -H "Authorization: Bearer feed-token" -H "Idempotency-Key: first-release" \
  -d '{"package": "libz", "version": "1.0.0", "day": 0}'

curl -s http://localhost:8080/summary -H "Authorization: Bearer ops-token"
```

The reset answers `204` with no body, the release `201`, the summary `200`.

The `/_test/` endpoints need no token: reset, export and import let anyone who can reach the
port replace or read everything, so publish the port only where that is acceptable.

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
| `internal/core` | state, rules, order of checks, retries, journal, export and import |
| `internal/planner` | which upgrades go on a plan |
| `internal/version` | version parsing, order and ranges |
