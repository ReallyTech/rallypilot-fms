# RallyPilot FMS

FRC off-season field management system: a single executable with a browser UI.

Operator and developer documentation, in Traditional Chinese and English: [docs/](docs/README.md).

## Development

Requires Go (see `go.mod`) and Node.js 24.

```bash
npm ci --prefix web
npm run build --prefix web
go run .
```

Open <http://localhost:8080>. On the first start, set the `admin` password from a browser on the same machine. `-reset-admin` gives a lost admin account a new password.

For front-end work, run `npm run dev --prefix web`; it proxies `/api` to the Go server.

```bash
go test ./...
```

The Driver Station service binds the field address `10.0.100.5`. When the host lacks it, the service listens on every interface and the match screens warn until the address appears. Away from the field, bind loopback and run the simulator:

```bash
go run . -ds-bind 127.0.0.1
```

```bash
go run ./tools/ds-sim -fms 127.0.0.1 -teams 254,1678,1114,971,118,2056
```

A data directory holds one event: `rallypilot.db` holds the event, `telemetry.db` holds match diagnostics, `logs/` holds the rotated log, `backups/` receives an automatic copy after each committed result, and `backups/upgrades/` a copy taken before each schema upgrade. The live databases use write-ahead logging, so the main file alone is incomplete while the server runs. Copy a file from `backups/`, or stop the server and copy the whole directory.

External displays subscribe to the WebSocket described in `api/field-stream-v1.schema.json`.

## Release builds

```bash
node tools/build.mjs
```

Executables for Windows and Linux are written to `build/`, along with the Windows package `rallypilot-fms-windows-<version>.zip`: the executable, the operator guide from `deploy/windows/README.txt`, and this checkout's `static/` media. Operators unpack it and double-click `rallypilot.exe`. Pushing a `v*` tag runs `.github/workflows/release.yml`, which builds the same files in CI and attaches them to a draft GitHub release. See `deploy/` for the systemd unit and the Linux-only Docker Compose file.

## Repository rules

Only source code is committed. Screenshots and reports stay out of git.

## License

MIT. See `LICENSE`.
