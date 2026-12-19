# Exposure, stage 1

Build and start, from this folder:

```sh
docker build -t exposure-stage-1 . && docker run --rm -e PORT=8080 -p 8080:8080 exposure-stage-1
```

Check it: `curl http://localhost:8080/health` answers `200` once the service is ready.

The image needs the network only while it is built. The running service needs none.

## Settings

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `8080` | port to listen on |
| `DATA_DIR` | `/data` in the container | where the journal is kept |
| `EXPOSURE_POLICY` | (our planner) | `starting` plans with the policy of specification §14 |

State lives in the container's `/data` and survives `docker restart`. Remove the
container, or call `POST /_test/reset`, to start empty.

## Tests

```sh
go test ./...
```
