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
| 觀眾螢幕 Audience | Main screen and stream: match, results, preview, rankings, bracket, break countdown and more | Orientation, background, sound |
| 場邊輔助螢幕 Wall | Large score and time during a match, the logo otherwise | Orientation, background |
| 播報員 Announcer | For the announcer at the desk: the match on the field and the next one, red and blue apart, each team with its school, location, robot, rookie year, rank and record, with the latest result in the rotating footer | None |
| 排隊 Queueing | The next five matches, each marked On field, Queue now or Later, with a full red and a full blue block of stations and team numbers; surrogates carry a SURROGATE tag. The top right shows whether the event runs on time. With Nexus, each match shows its Nexus status and estimated queue time and each team its pit | Background |
| 排名 Rankings | The ranking table: rank, team, ranking score (RS), each tiebreak the game manual sorts by (for 2026: average match points, average auto fuel, average tower points) with the sort order marked in the header (Sort 1, Tiebreak 1–3), W-L-T and matches played. When it does not fit, the whole table scrolls up in a loop, pausing on first place each time round. The audience rankings screen works the same way | Background |
| 聯盟賽對戰表 Bracket | Double or single elimination bracket in columns by round: winners on yellow, losers faded, the match on the field marked LIVE, and undecided places naming where they come from (such as Winner of M7 or Loser of M11). Every 15 seconds it swaps with the Alliance page, which lists each alliance's captain, picks and backup and fades eliminated alliances | Background |
| 場地監控（FTA） Field monitor | Team numbers, links and E-stops for all six stations | Background |
| 站位螢幕 Station | For the team at one station, in the mode match control picks: the team in large type with its name and rank (alliance in the playoffs), the screen filled with the alliance colour while the Driver Station is not connected and blinking while the robot is not, and the clock during a match; or the break countdown, the logo, blank, FIELD RESET or FIELD VOLUNTEERS | Station, background |
| 下方字幕 Lower third | Lower thirds alone, for streaming software to overlay | Background |
| 贊助商輪播 Sponsors | Cycles through images in `static\sponsors\` | Seconds per image, background |
| 錄影封面 Recording cover | Logo, event name and the loaded match, the cover OBS records before each match; see [chapter 8](08-publishing-reports.md#match-recording-with-obs) | — |

The announcer, queueing, rankings and bracket screens share one frame: the event name, screen title, a status chip, the clock and the logo across the top, and a footer that rotates through one line of information every 5 seconds (such as which match the rankings include, the next match time or who should queue), with a counter on the right.

**方向** (orientation) follows Settings › 活動 › field orientation; choose **翻轉** (flipped) for a single screen placed the other way. Audience, wall and lower-third screens default to a green background for chroma keying, with every element drawn opaque on top.

## What the audience screen shows

The **觀眾螢幕** section of match control switches it by hand: blank, logo, logo with backdrop, full-page preview, half-page preview, match, bracket, rankings, alliance selection, break countdown, message. Results appear through **提交並公布** (commit and post).

**賽前介紹（半頁）** (half-page preview) uses only the lower half of the screen, leaving the upper half for a camera in the streaming software. Every audience screen switches together.

**Bracket** looks like the pit bracket and swaps with the Alliance page every 15 seconds too. To stay readable from 5 to 10 metres, each match lists only the alliance number and captain; full lineups are on the Alliance page. The right of the title shows the match on the field or the champion.

**Logo** puts the logo alone over the video; **Logo（滿版）** (logo with backdrop) covers the whole green screen with a dark background, for the opening and breaks.

### Score bar

The match screen's score bar follows the layout used at official events:

- **Outer edge**: the alliance's three teams with their icons. A team already holding a yellow card from an earlier match has a yellow background; a red card or disqualification in this match gives a red one.
- **Playoffs**: one more yellow box at the outer edge with the alliance number.
- **Towards the middle**: fuel count, whether the hub is active, and the score.
- **Centre**: the logo, the time left and the match. When a playoff contest takes more than one match, the current series score follows the match name.

### Transitions

Every change of screen plays a transition of one to two seconds:

- **Logo**: a red and a blue bar push apart from the centre line and the logo appears between them; with the backdrop the bars travel to the screen edges.
- **Results**: the bars push the frame open, both alliances slide in, the scores count up from zero and land, then WINNER appears.
- **Half-page preview**: each alliance rides in on its own panel from its screen edge, the two meet at the centre line with a small recoil, then the title drops in.
- **From the logo to another screen**: the logo flies into the title or above the score bar's clock, without a blank in between.
- **From the preview to the match**: the frame splits down the middle, each half folds into its side of the score bar, then the clock pops out between them; going back to the preview plays it in reverse.
- **Between full-page screens** (results, rankings, bracket, alliance selection, full-page preview): the frame stays and only the contents slide across.

A change made during a transition waits for it to finish, then goes straight to the latest choice and skips the ones in between. Every transition only moves or masks; nothing turns half-transparent, so chroma keying leaves no ghosting.

### Automatic switching

**觀眾畫面自動切換** at the bottom of the display management page has its own save button:

| Rule | Default |
|---|---|
| Show the preview when a match loads | Off |
| Preview size (on match load, and for the **顯示賽前介紹** button in match control) | Full page |
| Show the match when it starts | On |
| Blank the screen after the match ends | On |
| Show results when they are posted | On |
| Show the countdown when a planned break starts | On |
| After a break, show | Full-page preview (or half-page preview, logo, or logo with backdrop) |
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
