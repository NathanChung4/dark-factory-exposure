# Exposure, stage 2

Build and start, from this folder:

```sh
docker build -t exposure-stage-2 . && docker run -d --name exposure-stage-2 -e PORT=8080 -p 8080:8080 exposure-stage-2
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
| `EXPOSURE_POLICY` | (our planner) | `starting` plans with the policy of specification §14 |

State lives in the container's `/data`, so it survives a restart of the
container, even after a kill:

```sh
docker kill exposure-stage-2     # or: docker stop exposure-stage-2
docker start exposure-stage-2
```

Removing the container removes the data with it. To start empty, remove it and run
it again, or call `POST /_test/reset`:

```sh
docker rm -f exposure-stage-2
```

## Taking over from stage 1

A stage 1 service's state moves over with its export. Every package in it is `plain`,
and the quarter goes on where it stopped:

```sh
curl -o state.json http://<stage-1 host>/_test/export
curl --data-binary @state.json http://localhost:8080/_test/import
```

## Tests

```sh
go test ./...
```
