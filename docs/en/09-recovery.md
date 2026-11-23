# 9. Faults and recovery

## The FMS crashes or loses power

Start `rallypilot.exe` again; everything is in `data\`.

| When it stopped | After the restart |
|---|---|
| During a match | The match is not kept and returns to not started; replay it. For fairness it never resumes partway |
| During review | Back in review with the score and draft intact; scorers submit again; a saved head-referee confirmation is preserved |
| While committing | The result is either fully committed or not at all, never half written |
| Committed, not posted | The result is kept; post it |

Tablets and displays reconnect by themselves.

## Automatic backups

- After every committed result, a copy of the database goes to `data\backups\`, named with the time, match and play number (e.g. `20261112-004558-f1m3-p1.db`). It runs in the background, so a failed backup never holds up the event. The newest 50 automatic result backups are kept; older ones are removed.
- Before a schema upgrade, a copy goes to `backups\upgrades\`.
- Before a restore or a clear, a copy goes to `backups\before-changes\`.

## Moving to a spare computer

1. Put the same RallyPilot version on the spare.
2. Copy the newest backup (the newest `.db` in `backups\`, or one downloaded from Settings › 活動 › 資料庫) to the spare's `data\rallypilot.db`. Or stop the original FMS and copy the whole folder.
3. Start it and sign in with the usual accounts.
4. Give the spare's field adapter `10.0.100.5`; tablets and displays find it again by themselves.

## Restoring a backup

Settings › 活動 › 資料庫 › **從備份還原** (restore from backup), administrators only. Choose the file and type the event name to confirm (the event key if there is no name).

- It replaces all data, accounts included. The data before the restore is backed up to `backups\before-changes\` first.
- No restart is needed. Everyone must sign in again afterwards.
- It is refused while a match runs or a result awaits review; a match that is only loaded is unloaded first.
- Backups from a newer FMS version, or files that are not RallyPilot databases, are refused. Older backups are upgraded.

## Clearing one level

Settings › 活動 › 資料庫 has three **清除** (clear) buttons. Each needs the event name typed to confirm and takes a backup first:

| Clear | Removes |
|---|---|
| 練習賽 Practice | Practice schedule, results and planned breaks |
| 資格賽 Qualification | Qualification schedule, results, planned breaks and rankings |
| 聯盟賽 Playoffs | Playoff schedule, results, planned breaks, alliances, alliance selection and bracket |

Other levels are untouched, and upload targets are updated to match.

## The system tab

Settings › 系統 (System), for administrators and FTAs, refreshed every 5 seconds:

- Version and uptime.
- Data folder, database size, newest backup, free disk space (yellow below 1 GB).
- Whether the field address (`-ds-bind`) is on this host, and this host's addresses.
- How many displays, scorer tablets and live data streams are connected.

## Match logs

**比賽記錄** (Match logs) in the side menu, for administrators, FTAs and scorekeepers. A timeline per station for every match: Driver Station and robot links, enabled state, battery voltage, trip time, lost packets and stops, with auto shaded grey. Enter a team number for a summary of all its matches (DS drops, robot drops, lowest voltage, highest trip time).

When a team says their robot dropped on the field, check here first whether it was the DS, the radio or the robot.

## Audit log and log file

- Settings › 帳號 › **稽核記錄** (audit log): who did what and when, including match commands, commits, corrections and settings changes. Filter it or export CSV.
- `data\logs\rallypilot.log`: the program log. Include it when reporting a problem.

## Common situations

Start with **服務狀態** (service status) in the side menu: it shows which service is down, why, and the button that retries it.

| Situation | What to do |
|---|---|
| Match control says the host is not on 10.0.100.5 | Check the field adapter's address. The DS service still listens on every interface, so you can carry on |
| The field network stays configuring or fails | Use the test buttons in Settings › 場地網路, then **重設網路** (reset network) |
| A station cannot start because its buttons are not ready | Its declared button source is down; fix it or bypass the station |
| Start is refused because a break countdown is running | Wait, or press **結束休息** (end break) |
| The next match will not load after an abort | Press **重設場地** (reset field) first |
| A scorer left without submitting | Press **提交並公布** and confirm; see [chapter 4](04-running-matches.md) |
| Tablets or displays cannot connect | Check the firewall allows public networks |
| An upload says it stopped retrying | Fix Settings › 上傳, then press **全部重新上傳** |
| Match control says Nexus cannot be reached | Check the FMS computer has internet and the key on Settings › 自動化; matches carry on and AutoQueue resumes with the next event |
| The 錄影 badge says OBS is not connected | Check OBS is open with its WebSocket server on, then press **重新連線** (reconnect) in Settings › 自動化. Matches carry on meanwhile |
