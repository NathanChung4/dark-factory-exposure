# Exposure, stage 4

Build and start, from this folder:

```sh
docker build -t exposure-stage-4 . && docker run -d --name exposure-stage-4 -e PORT=8080 -p 8080:8080 exposure-stage-4
```

Check it: `curl http://localhost:8080/health` answers `200` once the service is ready.

The dashboard for operations is at `http://localhost:8080/dashboard`; it asks for
the ops token.

The image needs the network only while it is built. The running service needs none.

## Settings

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `8080` | port to listen on |
| `DATA_DIR` | `/data` in the container | where the journal is kept |
| `EXPOSURE_POLICY` | (our planner) | `starting` plans with the policy of specification §14, leaving off what is accepted. It is for measuring only, as what the planner is compared with: leave it unset to run the service |

State lives in the container's `/data`, so it survives a restart of the
container, even after a kill:

```sh
docker kill exposure-stage-4     # or: docker stop exposure-stage-4
docker start exposure-stage-4
```

Removing the container removes the data with it. To start empty, remove it and run
it again, or call `POST /_test/reset`:

```sh
docker rm -f exposure-stage-4
```

## Taking over from an earlier stage

A stage 1, 2 or 3 service's state moves over with its export, and the quarter goes on
where it stopped. Releases made before stage 3 require nothing, and every stage 1
package is `plain`:

```sh
curl -o state.json http://<old service>/_test/export
curl --data-binary @state.json http://localhost:8080/_test/import
```

The export records the highest day its service accepted. No scan can be dated before
that day (`409 stale_time`), and `known` must be at least that day.

An export of stage 1 or 2 also says nothing about the days before it, so `as_of` can
ask about that service's last day and later, not earlier.

## Tests

```sh
go test ./...           # everything
go test -short ./...    # fewer random histories
```

`tests/spec/` holds a second set of checks that runs against a running container; see
`tests/spec/run.sh`.
