# 8. Publishing and reports

## Upload settings

Settings › 上傳 (Upload), administrators only. Secrets are write-only: once saved the page only says they are set, and leaving the field blank keeps them.

### Scoreboard

Enter the address, event code, key ID and secret.

- **Every upload sends the full data set.** Uploads start once a schedule is activated; results go up when they are **posted**, not when committed.
- Withdrawing or regenerating a schedule deletes its matches on the site too; correcting an official result resends automatically.
- The generic season (total score only) needs a custom season on Scoreboard, defined in [`deploy/scoreboard/custom-generic.v1.json`](../../deploy/scoreboard/custom-generic.v1.json).

### The Blue Alliance

- **Read API Key**: for reading; request your own on your TBA account page. Used to import team details and avatars, and by "download team details from TBA when adding teams".
- **Auth ID / Auth Secret**: for writing, issued by TBA for this event. Used to upload the team list, schedule, results, rankings, alliances and awards.
- TBA only receives the parts that changed.

**從 TBA 匯入隊伍資料** (import team details from TBA) fills in name, location, rookie year, robot name and avatar, optionally overwriting existing values. Fields TBA leaves blank never overwrite values you entered.

### Status and resending

Below the settings, each target shows its state: 已同步 (in sync), 等待上傳 (pending), 上傳失敗 (failed, retrying in a few seconds) or 已停止重試 (stopped retrying). When a site is unreachable, matches carry on; data queues in the background and catches up once the site returns.

Errors that will not fix themselves, such as a wrong secret, stop the retries. Fix the settings, then press **全部重新上傳** (resend everything), which sends all current public data again. **上傳內容預覽** (upload preview) shows exactly what would be sent.

### When data becomes public

- Results, rankings, winners and playoff advancement update on **post**. Public pages, displays and uploads exclude review edits and unposted official results; the live match feed still shows the score as the match ended until posting.
- Award winners stay private until **上傳獎項** (upload awards); see [chapter 6](06-playoffs-awards.md#awards).

## Reports and exports

**輸出 › 報表與匯出** (Output › Reports) in the side menu. Printable reports open in a new tab with only a title, a table and a footer, ready to print or save as PDF; printed reports are in English. CSV files open in Excel.

| Report | Contents |
|---|---|
| Team list | Names, locations and rookie years |
| Practice and qualification schedules | Activated schedules and matches per team |
| Playoff schedule | Visible playoff matches |
| Rankings | Rankings from posted results |
| Match results | Posted qualification and playoff results |
| Playoff alliances | Alliance members and advancement |
| Playoff bracket | Order, wins and winners |
| Backup teams | Teams not picked, by rank |
| Qualification and playoff cycle times | Start, commit and post times |
| Result corrections | When, by whom and why |
| Awards | Including winners not yet published, for staff |
| WPA keys | CSV for the radio programming station; keep it safe |

**備份** (backup) downloads a full copy of the database that can restore the whole event. It contains password hashes and WPA keys; keep it safe. It excludes `telemetry.db` and the `static/` media; copy those separately if needed.
