# 10. Development

## Requirements

- Go (version in `go.mod`)
- Node.js 24
- `go test -race` needs a cgo compiler; on Windows, LLVM-MinGW works.

## Build and run

```bash
npm ci --prefix web
npm run build --prefix web
go run . -addr :8080 -ds-bind 127.0.0.1
```

For front-end work, `npm run dev --prefix web` proxies `/api` to the Go server. The built front end is embedded in the executable, so a release is a single file.

```bash
go test ./...
npm run typecheck --prefix web
```

`node tools/build.mjs` builds release executables for Windows and Linux amd64/arm64 and the Windows package zip into `build/`.

To release, push a version tag such as `v0.1.0`. The Release workflow runs the CI checks, builds the files, and attaches the Windows zip, both Linux executables and `SHA256SUMS.txt` to a **draft** release; review it on GitHub, then publish. Event media is not in git, so the release zip has an empty `static` folder.

## Simulators

A whole event can run without hardware. Each simulator lives under `tools/`; start it with `go run ./tools/<name>` and see `-h` for options.

| Tool | Simulates |
|---|---|
| `ds-sim` | Many Driver Stations and robots |
| `ap-sim` | The VH-113 access point |
| `plc-sim` | A Modbus PLC; press E-stops and change counters from its prompt |
| `station-sim` | A station node and button box |
| `scoreboard-sim` | The Scoreboard site |
| `tba-sim` | The Blue Alliance; point the FMS at it with `-tba-url` |
| `obs-sim` | OBS Studio's WebSocket server; prints each request FMS makes |
| `teamsign-sim` | One team sign's agent; pair it with its code, then press its E-stop or unplug its board from the prompt; it keeps the volume and match sound switch FMS sets |
| `nexus-sim` | Nexus for FRC; point the FMS at it with `-nexus-url`, feed it a JSON file of matches, announcements and pits, and it prints each AutoQueue event |
| `fault-proxy` | Injects latency, drops and other faults into a device connection |

The OpenWrt router can be tested with the official x86-64 image under QEMU.

## Architecture

One Go process runs one event on one field.

| Package | Responsibility |
|---|---|
| `arena` | The match state machine; a single writer that does no I/O in its loop |
| `flow` | Load, review, commit, post, breaks and cycle time; joins the arena to the database |
| `ds` | The Driver Station protocols (older and 2027) |
| `fieldnet`, `plc`, `stationnode`, `fielddevices` | Access point, router, PLC, station nodes |
| `scoring`, `season` | Scoring and season rules packs (`frc2026`, `generic`) |
| `results`, `schedule`, `playoff`, `allianceselect` | Results, schedules, brackets, alliance selection |
| `presentation`, `displays` | Audience screen state and display management |
| `publish`, `tbaimport` | Scoreboard and TBA |
| `recording`, `obsws` | Automatic match recording and the OBS WebSocket client |
| `nexus` | Nexus for FRC: AutoQueue, lineups and pit information |
| `teamsign` | Team sign pairing, management and stop buttons |
| `store` | SQLite, migrations, backup and restore |
| `telemetry` | About 500 ms per-team link records in `telemetry.db` |
| `api` | HTTP and WebSocket |
| `messages` | Operator messages in English from the shared catalog `web/src/messages.json` |

Principles:

- A live score is kept in memory only; it becomes a draft when the match ends; commit makes the draft official; posting updates winners, rankings, playoff advancement and the upload outbox in one transaction.
- Public data reads posted results only.
- Every external device sits behind an interface with a simulator.
- Each season is a Go rules pack; there is no declarative engine or scripting.
- The back end sends every message in English. Each operator message has a code in `web/src/messages.json` with its English and Chinese; an API error carries `code` and `params` beside the English `detail`, and the console shows the Chinese by code, or by matching the English sentence for status text that has no code. A Go test checks that every code used is in the catalog and that both languages take the same placeholders.

Protocol documents are in `api/`: the field stream WebSocket for displays, the station node protocol and the PLC Modbus map.

## Contributing

- Commit source code only. Screenshots, reports, databases and build output stay out of git.
- Match mechanisms follow the FRC FMS manual and Cheesy Arena's behaviour and layout, but no Cheesy Arena code is copied.
- Choose names that say what a thing is for.
