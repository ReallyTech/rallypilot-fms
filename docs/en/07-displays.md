# 7. Displays

Every display is a browser page, so any screen, streaming stick or computer that can open a web page can be one. Audience-facing screens are in English.

## Adding a display

1. On that screen, open `http://10.0.100.5:8080/display`. It shows a pairing code.
2. In the side menu open **輸出 › 顯示器 › 管理與指派** (Output › Displays › Manage; administrators, FTAs, scorekeepers) and find the same code under **等待指派** (waiting).
3. Give it a name, choose the screen and its parameters, and save. The screen switches at once and its address becomes that display's own address.

After a restart or reload the screen comes back to the same view. You can also create a display first under **新增顯示器** (new display) and open the address from the table on the screen.

Each row saves on its own: a changed row turns yellow with its own save and revert, and only that screen reloads. The **狀態** (status) column shows whether it is online.

The displays submenu also has a preview of each screen type, opened in a new tab without assignment.

## Screen types

| Screen | Purpose | Parameters |
|---|---|---|
| 觀眾螢幕 Audience | Main screen and stream: match, results, preview, rankings, bracket, break countdown and more | Orientation, background, sound, preview size |
| 場邊輔助螢幕 Wall | Large score and time during a match, the logo otherwise | Orientation, background |
| 播報員 Announcer | The current match, teams and scores for the announcer | None |
| 排隊 Queueing | The next matches' teams, with whether the event runs on time above | Background |
| 排名 Rankings | The ranking table | Background |
| 聯盟賽對戰表 Bracket | Double or single elimination bracket | Background |
| 場地監控（FTA） Field monitor | Team numbers, links and E-stops for all six stations | Background |
| 站位螢幕 Station | One station's team and status, for the team at that station | Station, background |
| 下方字幕 Lower third | Lower thirds alone, for streaming software to overlay | Background |
| 贊助商輪播 Sponsors | Cycles through images in `static\sponsors\` | Seconds per image, background |

**方向** (orientation) follows Settings › 活動 › field orientation; choose **翻轉** (flipped) for a single screen placed the other way. Audience, wall and lower-third screens default to a green background for chroma keying, with every element drawn opaque on top.

The audience screen's **賽前介紹** (preview) parameter is **整頁** (full page) or **半頁** (half page). The half page uses only the lower half of the screen, leaving the upper half for a camera in the streaming software.

## What the audience screen shows

The **觀眾螢幕** section of match control switches it by hand: blank, logo, logo with backdrop, preview, match, bracket, rankings, alliance selection, break countdown, message. Results appear through **提交並公布** (commit and post).

**Logo** puts the logo alone over the video; **Logo（滿版）** (logo with backdrop) covers the whole green screen with a dark background, for the opening and breaks.

### Transitions

Every change of screen plays a transition of one to two seconds:

- **Logo**: a red and a blue bar push apart from the centre line and the logo appears between them; with the backdrop the bars travel to the screen edges.
- **Results**: the bars push the frame open, both alliances slide in, the scores count up from zero and land, then WINNER appears.
- **From the logo to another screen**: the logo flies into the title or above the score bar's clock, without a blank in between.
- **From the preview to the match**: the preview's frame folds straight into the score bar.
- **Between full-page screens** (results, rankings, bracket, alliance selection, full-page preview): the frame stays and only the contents slide across.

A change made during a transition waits for it to finish, then goes straight to the latest choice and skips the ones in between. Every transition only moves or masks; nothing turns half-transparent, so chroma keying leaves no ghosting.

### Automatic switching

**觀眾畫面自動切換** at the bottom of the display management page has its own save button:

| Rule | Default |
|---|---|
| Show the preview when a match loads | Off |
| Show the match when it starts | On |
| Blank the screen after the match ends | On |
| Show results when they are posted | On |
| Show the countdown when a planned break starts | On |
| After a break, show | Preview (or logo, or logo with backdrop) |
| Final score stays up after the match | 3 s (0–60) |
| Posted results stay up | 15 s (0–600) |

After a result is posted, a following break or preview waits for the result hold time. A manual switch always wins.

## Sounds and images

The `static\` folder (or the folder given with `-static`) holds files supplied for the event:

| Path | Contents |
|---|---|
| `static\audio\` | `Start Auto_normalized.wav`, `Start Teleop_normalized.wav`, `Start of End Game_normalized.wav`, `Match End_normalized.wav`, `Match Pause_normalized.wav` (played on abort) |
| `static\teams\<number>.png` | Team images; without one the TBA avatar is used, then a built-in pixel icon |
| `static\sponsors\` | Sponsor slides |

Sounds play only on audience screens with the sound parameter on. Browsers usually need one click on the page before they allow sound.
