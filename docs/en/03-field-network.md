# 3. Field network and devices

Settings › 場地網路 (Field network), for administrators and FTAs. Every external device has its own enable switch, and the FMS only tries to reach a device once it is enabled. **測試連線** (test connection) under each card checks it at once and shows the result.

## Network layout

| Item | Address |
|---|---|
| FMS host | `10.0.100.5` |
| Team subnets | `10.TE.AM.0/24`; the FMS checks each DS address against its team number |
| VLANs | Red 1/2/3 are 10/20/30, blue 1/2/3 are 40/50/60 |

Driver Stations connect over TCP 1750 and UDP 1160/1121 (1120 for older Driver Stations in lite mode). Both the older and the 2027 Driver Station protocols are supported.

## Driver Station

- **管理場地網路** (manage field network): when on, every match load reconfigures the six team networks on the access point and router. When off, loading leaves network devices alone, for venues that run their own network.
- **Driver Station Lite 模式**: for events without physical station buttons; teams can stop their robot with the Driver Station's space bar.
- **網路設定逾時** (network setup timeout): network setup taking longer than this fails; default 30 s, at most 300 s.

When the host lacks the field address, this card shows "FMS 主機沒有在場地位址 10.0.100.5，系統仍在監聽 DS 中。" (the host is not on 10.0.100.5; the DS service is still listening). Driver Stations can still connect.

With "使用 Driver Station" turned off in the event settings, loading a match bypasses every station and skips network setup, so the field runs on the timer and screens alone.

## Access point (VH-113)

Enter its address, channel and admin password. When a match loads, the FMS writes the six teams' SSIDs and WPA keys to the access point. WPA keys are managed in Settings › WPA 金鑰.

## Router (OpenWrt)

The FMS configures each VLAN's subnet and DHCP through OpenWrt's HTTP API (ubus/UCI). OpenWrt 24.10 or later is required.

- **VLAN 裝置名稱** (VLAN device name): a template containing `%d`, such as `br-lan.%d`; `%d` becomes the VLAN number.
- **閘道主機號** (gateway host): the last octet of each team subnet's gateway, e.g. `4` for `10.TE.AM.4`.

All six VLANs are reconfigured for every match, not only the stations that changed, so nothing from the previous lineup is left behind.

## PLC

The FMS is a Modbus TCP client and the PLC the server; default port 502, unit 1. The point map is in [`api/plc-modbus-v1.md`](../../api/plc-modbus-v1.md).

- Read: field E-stop, each station's E-stop and A-stop, each button box's wiring health, and season counters (for 2026, each alliance's hub count).
- Written: heartbeat, the match reset pulse, the stack light (red, blue, orange, green, buzzer), the field reset light, and season outputs (for 2026, hub motors and lights).
- The PLC must drop its outputs when the heartbeat stops.
- Season point addresses can be changed on this card, which also shows live values.

If the PLC stops answering mid-match, every robot is disabled and the match clock keeps running; robots are enabled again once the PLC answers.

## Station buttons

Choose where each station's stop buttons come from: **無** (none), **站位節點** (station node), **站位看板** (team sign) or **PLC**. The source is declared here, not guessed from what happens to be connected. A match cannot start while a declared source is down, unless that station is bypassed.

If a source drops mid-match, that robot is disabled without latching. When the source returns, the FMS compares press counters; a missed E-stop latches the station's E-stop; a missed A-stop latches its A-stop only if the match is still in auto.

## Station nodes

A station node is a small computer at each driver station (for example an RK3399/RK3566 with a Pico button box) that runs the station screen and buttons. The protocol is in [`api/station-node-v1.schema.json`](../../api/station-node-v1.schema.json).

Pairing works like displays:

1. When a node starts, it shows a four-character pairing code and appears under **等待配對** (waiting).
2. Check the code, choose a station, enter a label (e.g. "Red 1 button box") and press **配對** (pair).
3. The FMS issues the node a token; it reconnects by itself from then on, with no IP addresses to set.

**識別** (identify) makes the node show a prompt on its screen so you can find it on the field.

## Team signs

A team sign (ReallyBox) is the board at each driver station with a screen for the field and one for the drivers, and a board for its stop buttons. Its agent connects to `/api/v1/teamsigns/connect` and is managed under **輸出 › 站位看板** (Output › Team signs), which also holds the other station nodes now:

1. An unpaired sign shows a four-character code on both screens and appears under **等待配對** (waiting).
2. Enter a name, choose a station and press **配對** (pair). FMS gives the sign a token, and it reconnects by itself from then on, with no IP addresses to set. A station takes one sign; **依序分派 R1–B3** (assign in order) assigns them all at once.
3. Each sign shows whether it is online and reporting, its link to FMS, its button board, its E-stop and temperature. **辨識** (identify) flashes its name and LEDs; the screen menu holds it on standby, blank, the logo, field reset, field volunteers or the break countdown, or lets it follow FMS; the backlight and each screen's power can be changed where the sign supports it. A sign with a speaker also has a **比賽音效** (match sounds) switch for the auto, teleop, endgame, match end and abort sounds, a **音量** (volume) slider, and **試播** (test), which plays the chosen sound at once, even with match sounds off. The sign keeps these settings across restarts. **取消配對** (unpair) tells the sign and stops its token.

A sign's E-stop only stops its robot when that station's button source is **站位看板**. The source belongs to the station, not the sign, so moving a sign leaves it behind: its old station then cannot start, and on its new station the sign's card warns that its E-stop does nothing there and offers **把 B3 改成站位看板** (make B3 use the team sign). During a match every press counts, even one pressed and released between two reports: the press count moving is enough to latch the E-stop, for station nodes too. A sign that stops reporting for five seconds then counts as lost, which disables the robot without latching. An E-stop that reads as pressed for more than ten seconds on a connected board usually means a supply or wiring fault, and the page asks for a check. When the inputs' own supply is off, all five inputs read as on, which a normally closed button would show as released; the sign then reports its buttons as lost and the page shows 載板輸入沒電 (board inputs unpowered).

## E-stop and bypass

- **Station E-stop**: latches; that robot stays disabled until the match ends.
- **Field E-stop** (場地急停): disables every robot and ends the match; it does not go to review. The physical button, the head referee's tablet and the PLC can all trigger it.
- **Bypass**: before a match, removes an absent or sitting-out station from the start conditions. During a match, bypass is a temporary, unlatched disable, for example after a robot hits the wall in auto. Removing it mid-match asks for confirmation and enables the robot again.

## Start conditions

Loading a match sets up the network by itself. A failed setup shows its reason in match control but does not block the start: a robot cannot link without the network, so the station checks already cover it. An E-stop held down blocks the start and names the station. Starting a match needs every station's Driver Station and robot connected, or bypassed, and every declared button source healthy. The FTA gives permission to start verbally; the system asks for no extra confirmation.
