# 2. Event setup

The first time through, the **設定精靈** (Setup wizard) in the side menu walks the steps in order: settings → teams → practice schedule → qualification schedule → activate → playoffs → awards. Each step also has its own page for later changes.

## Settings tabs

**設定** (Settings) in the side menu has category tabs. Administrators see them all; FTAs see only Field network, WPA keys and System.

| Tab | Contents |
|---|---|
| 活動 Event | Name, event key, season, teams per alliance, Driver Station use, alliance count, playoff format, backup limit, field orientation, logo, database |
| 比賽設定 Game | Phase lengths, RP thresholds, foul points |
| 場地網路 Field network | Driver Station, access point, router, PLC, station buttons, station nodes; see [chapter 3](03-field-network.md) |
| 上傳 Upload | Scoreboard and The Blue Alliance; see [chapter 8](08-publishing-reports.md) |
| 自動化 Automation | Automatic match recording with OBS and Nexus for FRC; see [chapter 8](08-publishing-reports.md#match-recording-with-obs) |
| WPA 金鑰 WPA keys | Each team's wireless key |
| 帳號 Accounts | Accounts, roles, sign-in settings, audit log |
| 系統 System | Version, folders, backups, disk space, addresses, connections; see [chapter 9](09-recovery.md) |

### Event

- **活動代碼 Event key**: e.g. `2026tpe`, used for Scoreboard and TBA uploads.
- **賽季 Season**: each season is a separate rules pack. Available: 2026 REBUILT and "通用（只記總分）" (generic, total score only). The generic season records each alliance's total: a win is 3 RP, a tie 1 RP, and a tied playoff match is replayed. The season locks once any result exists.
- **每聯盟隊數 Teams per alliance**: 1–3; unused stations stay empty. Locks once a schedule exists.
- **使用 Driver Station**: when off, loading a match bypasses every station and leaves the network alone. Use it for events that only need the timer, sounds and screens.
- **新增隊伍時從 The Blue Alliance 下載隊伍資料**: fills in team details from TBA when teams are added; needs the TBA Read API Key on the Upload tab.
- **聯盟數、賽制 Alliances and format**: 2–8 alliances, double or single elimination. Both lock once alliance selection starts.
- **替補上限 Backup limit**: how many backup teams each alliance may call in; default 1.
- **場地方向 Field orientation**: as seen from the scoring table, choose 「紅方在左、藍方在右」 (red on the left) or 「藍方在左、紅方在右」 (blue on the left). Match control and every display follow it; flip a single display placed the other way in display management.
- **活動標誌 Logo**: resized without distortion to a fixed canvas and stored in the database.

### Game

A phase length of 0 skips that phase; changes apply from the next match load. RP thresholds and foul points depend on the season. Scoring settings lock once results exist.

## Teams

**隊伍** (Teams): the team list on the left, the selected team's details on the right (name, school, location, rookie year, robot name and so on).

- Add one: enter the team number.
- Import CSV: header `number,name`, with an optional `wpaKey` column.
- Import from TBA: Settings › Upload › "從 TBA 匯入隊伍資料" fills in name, location, rookie year, robot name and avatar. Teams without an avatar get one of the built-in pixel icons.

## Schedule

**賽程** (Schedule): practice and qualification schedules are built separately.

1. Set one or more **時段** (time blocks): start, end and cycle time in minutes. Gaps between blocks are breaks or lunch and become planned breaks automatically.
2. Set **每隊場數** (matches per team). The page shows how many matches the blocks hold and how many more one extra match per team would need.
3. Press **產生賽程** (generate) and check the list and each team's first match.
4. Press **啟用賽程** (activate). Only then is the schedule public and loadable in match control, and Scoreboard uploads start.

A schedule cannot be regenerated once it has results. After regenerating, activate it again. **列印賽程** opens the printable English version.

## Planned breaks

**休息時段** (Breaks) plans a break before a given match, with a length and an on-screen label (English, matching the audience screens). The countdown starts when the previous match's result is posted, and each break runs only once. A running countdown can be extended or ended early. **The next match cannot start while a break countdown runs**: wait or end the break first.

## Accounts and roles

Settings › 帳號 (Accounts), administrators only. One account per person.

| Role | Can do |
|---|---|
| 管理員 Admin | Everything |
| FTA | Field network, field monitor, match logs, load, start and abort matches, displays |
| 場控 Scorekeeper | Load, start and abort matches, commit and post, correct results, alliance selection, playoff schedule, breaks, displays |
| 主裁判 Head referee | Fouls, cards, confirming the score, abort, field E-stop, bypass, field lights |
| 裁判 Referee | Fouls and cards |
| 人工記分員 Scorer | Game scoring |

- **批次建立** (batch create): e.g. `ref1`–`ref6` with generated passwords shown once; print them for the people concerned.
- Generated passwords are 12 lowercase letters and digits without look-alike characters. Chosen passwords need at least 8 characters (at most 72 bytes).
- **登入設定** (sign-in settings): idle sign-out after 3–6 hours (default 4), extended by activity; every session ends after 18 hours.
- **稽核記錄** (audit log): who did what and when, with filters and CSV export.

## WPA keys

Settings › WPA 金鑰 (administrators and FTAs). Each team has a key. Generated keys are 10 characters using only letters and digits that are hard to confuse; a key can also be typed in or imported with the team CSV, as 8–63 printable characters. Keys can be regenerated or exported as CSV for the radio programming station.

Regenerating invalidates every radio already programmed, so do it before teams program their radios. Only administrators and FTAs can see the keys; they never appear in public data.
