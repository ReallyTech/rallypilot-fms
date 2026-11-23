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

## Match recording with OBS

Settings › 自動化 (Automation), administrators only. FMS drives OBS Studio 28 or later through its built-in WebSocket server and records every practice, qualification and playoff match. Test matches are not recorded.

1. In OBS, open **Tools › WebSocket Server Settings**, enable the server and note the port and password.
2. In FMS, tick **啟用自動錄影** (enable automatic recording), enter the OBS address, port and password, and press **儲存並連線** (save and connect). The password is write-only.
3. The status card shows the OBS version, whether it is recording, the recording folder and the address OBS loads the FMS pages from. FMS reconnects by itself when OBS restarts.

On connecting, FMS creates two scenes in OBS:

| Scene | Contents |
|---|---|
| RallyPilot Cover | The cover page: event logo, event name and the match on the field |
| RallyPilot Match | The audience display as an overlay with a transparent background (RallyPilot Overlay) |

Add your cameras to **RallyPilot Match** below RallyPilot Overlay, so the score bar sits on top. Apart from switching the program scene and naming each file (your own file name format is put back after every recording), FMS only changes its own two scenes and their pages.

How each match is recorded:

- **Load**: OBS switches to the cover, records it for the cover seconds (3 by default), then pauses.
- **Start**: OBS switches to the match scene and resumes, so the video holds the match from its first second.
- **Post**: OBS keeps recording for the seconds set under 公布後續錄秒數 (10 by default), so the posted score is in the video, then stops. If the next match loads meanwhile, its cover follows straight after.
- An abort, a discarded result, closing FMS, or turning recording off or pointing it at another OBS stops the recording at once. Pressing **重新連線** (reconnect) or changing the seconds mid-match does not. Loading another match before the start leaves a short file that holds only the cover.
- Files are named after the event key and match, such as `2026tpe_qm12 2026-03-14 10-21-33`. The last 20 files OBS reported are listed under **最近錄影** (recent recordings).

If FMS stops without closing properly, OBS is left holding a paused cover. On reconnecting, FMS stops a paused recording on RallyPilot Cover, since nobody else records there, and sets OBS back to its default file name format.

When OBS shares its encoder between streaming and recording it cannot pause. FMS notices once, says so, and from then on records the cover for its few seconds at the start of each match instead, covering the start of autonomous on the video.

OBS problems never block a match: match control shows a 錄影 (recording) badge in the auxiliary panel, red when OBS is unreachable.

### Canvas

FMS pages are drawn at 1920×1080. When OBS's canvas or frame rate differs, the 畫布 (canvas) card offers **套用建議畫布** (apply suggested canvas). OBS refuses the change while it streams, records or runs its virtual camera. Scenes you built yourself are not rescaled, so check their layout afterwards.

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
