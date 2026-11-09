# RallyPilot FMS

FRC off-season field management system: a single executable with a browser UI.

## Development

Requires Go (see `go.mod`) and Node.js 24.

```bash
npm ci --prefix web
npm run build --prefix web
go run .
```

Open <http://localhost:8080>. The first start prints a generated `admin` password once.

For front-end work, run `npm run dev --prefix web`; it proxies `/api` to the Go server.

```bash
go test ./...
```

The Driver Station service binds the field address `10.0.100.5` and retries until it exists. Away from the field, bind loopback and run the simulator:

```bash
go run . -ds-bind 127.0.0.1
```

```bash
go run ./tools/ds-sim -fms 127.0.0.1 -teams 254,1678,1114,971,118,2056
```

External displays subscribe to the WebSocket described in `api/field-stream-v1.schema.json`.

## Release builds

```bash
node tools/build.mjs
```

Executables for Windows and Linux are written to `build/`. See `deploy/` for the systemd unit and the Linux-only Docker Compose file.

## Repository rules

Only source code is committed. Screenshots and reports stay out of git.
