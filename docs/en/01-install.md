# 1. Install and start

RallyPilot FMS is one executable. It serves the web UI, the Driver Station service and the database; there is no separate database or web server to install.

## Windows package

The release file `rallypilot-fms-windows-<version>.zip` contains:

| Item | Purpose |
|---|---|
| `rallypilot.exe` | The FMS |
| `static\` | Sounds, team images and sponsor images, supplied per event |
| `使用說明.txt` | A short operator guide in Chinese |
| `data\` | Created on first start; holds everything for this event |

Unpack the folder somewhere fixed, such as `C:\RallyPilot\`. The folder is the event: to move to a spare laptop, stop the FMS and copy the whole folder.

### Field network adapter

Give the adapter on the field network the fixed address `10.0.100.5`, mask `255.255.255.0`, no gateway. From an administrator PowerShell (replace the adapter name; list names with `Get-NetAdapter`):

```powershell
New-NetIPAddress -InterfaceAlias "Ethernet" -IPAddress 10.0.100.5 -PrefixLength 24
```

Without `10.0.100.5` the FMS still runs: the Driver Station service listens on every interface and match control and the field monitor show a yellow warning. The warning clears a few seconds after the address appears; no restart is needed.

### Starting

1. Double-click `rallypilot.exe`. Keep the console window open; closing it stops the FMS.
2. If Windows shows "Windows protected your PC", choose "More info" → "Run anyway".
3. When the firewall asks, allow both **private** and **public** networks. Field networks are often classed as public, and allowing only private keeps tablets and displays out.
4. On **this computer**, open <http://localhost:8080> and set the password for `admin`. This page only works on the FMS host itself.
5. Other devices open `http://10.0.100.5:8080`.

If the firewall prompt was dismissed, add the rule by hand:

```powershell
netsh advfirewall firewall add rule name="RallyPilot FMS" dir=in action=allow program="C:\RallyPilot\rallypilot.exe" enable=yes
```

### Before the event

- Plug in power. The computer does not sleep while the FMS runs (the screen may still turn off).
- Pause Windows Update so the host does not restart mid-event.
- Close other programs that use the network or CPU heavily.

## Linux

Releases also include Linux amd64 and arm64 executables. `deploy/rallypilot.service` is a systemd example that keeps data in `/var/lib/rallypilot`. `deploy/compose.yaml` is a Docker Compose example; it must use `network_mode: host` because Driver Stations need the host's field network directly. Docker Desktop on Windows cannot provide that, so use the `.exe` on Windows.

## Command-line options

On Windows, make a shortcut, add options after the target, and set "Start in" to the FMS folder.

| Option | Default | Meaning |
|---|---|---|
| `-addr` | `:8080` | Web listen address, e.g. `-addr :80` |
| `-data` | `data` | Data folder; one folder is one event |
| `-static` | `static` | Read-only folder of sounds and images |
| `-ds-bind` | `10.0.100.5` | Field address for Driver Station traffic; empty means all interfaces |
| `-ds-no-station-check` | off | Skip checking that a DS address is in its team's subnet; for flat test networks |
| `-tba-url` | TBA | The Blue Alliance base URL; point it at `tools/tba-sim` for testing |
| `-secure-cookies` | off | Set when serving behind an HTTPS proxy |
| `-reset-admin` | | Give `admin` a new random password, print it and exit |
| `-version` | | Print the version and exit |

## The data folder

| Path | Contents |
|---|---|
| `rallypilot.db` | The event database: event, teams, schedule, results, accounts, settings. Backups copy only this file |
| `telemetry.db` | Match logs: per-team links, voltage and trip time |
| `backups\` | A copy after every committed result |
| `backups\upgrades\` | A copy before each schema upgrade |
| `backups\before-changes\` | A copy before a restore or a clear |
| `logs\rallypilot.log` | The log, up to 10 MB per file plus 5 old files |

The live database uses write-ahead logging, so copying `rallypilot.db` alone while the FMS runs is incomplete. Take a file from `backups\`, download one from Settings › 活動 (Event) › 資料庫 (Database), or stop the FMS and copy the whole folder.

## Upgrading

1. Stop the FMS.
2. Replace `rallypilot.exe`; leave `data\` alone.
3. Start it. If the schema changes, a backup is taken to `data\backups\upgrades\` first.

To go back: stop the FMS, restore the old executable, copy the pre-upgrade backup to `data\rallypilot.db`, and delete `rallypilot.db-wal` and `rallypilot.db-shm`.

## Lost admin password

Stop the FMS, open a terminal in its folder and run:

```powershell
.\rallypilot.exe -reset-admin
```

The new password is shown once. Sign in and change it.
