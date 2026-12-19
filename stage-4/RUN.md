# Exposure, stage 3

Build and start, from this folder:

```sh
docker build -t exposure-stage-3 . && docker run -d --name exposure-stage-3 -e PORT=8080 -p 8080:8080 exposure-stage-3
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
| `EXPOSURE_POLICY` | (our planner) | `starting` plans with the policy of specification §14. It is for measuring only, as what the planner is compared with: leave it unset to run the service |

State lives in the container's `/data`, so it survives a restart of the
container, even after a kill:

```sh
docker kill exposure-stage-3     # or: docker stop exposure-stage-3
docker start exposure-stage-3
```

Removing the container removes the data with it. To start empty, remove it and run
it again, or call `POST /_test/reset`:

```sh
docker rm -f exposure-stage-3
```

## Taking over from an earlier stage

A stage 1 or stage 2 service's state moves over with its export, and the quarter goes on
where it stopped. Releases made before require nothing, and every stage 1 package is
`plain`:

```sh
curl -o state.json http://<old service>/_test/export
curl --data-binary @state.json http://localhost:8080/_test/import
```

An export of an earlier stage says nothing about the days before it, so `as_of` can ask
about that service's last day and later, not earlier.

## Tests

```sh
go test ./...
```
