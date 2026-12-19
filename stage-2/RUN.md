# Exposure, stage 1

Build and start, from this folder:

```sh
docker build -t exposure-stage-1 . && docker run -d --name exposure-stage-1 -e PORT=8080 -p 8080:8080 exposure-stage-1
```

Check it: `curl http://localhost:8080/health` answers `200` once the service is ready.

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
docker kill exposure-stage-1     # or: docker stop exposure-stage-1
docker start exposure-stage-1
```

Removing the container removes the data with it. To start empty, remove it and run
it again, or call `POST /_test/reset`:

```sh
docker rm -f exposure-stage-1
```

## Tests

```sh
go test ./...
```
