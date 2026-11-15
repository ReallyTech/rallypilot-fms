# 6. Alliance selection, playoffs and awards

The operator UI calls the playoffs 「聯盟賽」; the API and TBA still say `playoff`.

## Alliance selection

**聯盟選擇** (Alliance selection) in the side menu, for scorekeepers, FTAs, head referees and administrators. Only scorekeepers and administrators can start, save or cancel selection; FTAs can perform selection actions. The alliance count and format come from Settings › 活動 and lock once selection starts.

1. Press **開始選擇** (start). Selection follows the current qualification rankings, which decide the captains. The empty alliance table shows from the start.
2. When a captain picks, click the team under **可選隊伍** (available teams), then **接受** (accept) or **拒絕** (decline). A team that declined cannot be invited again but can still be a captain.
3. **未到場** (absent) removes a team that is not present from the list, after a confirmation.
4. Every step is saved and **復原上一步** (undo) steps back. **取消選擇** (cancel) discards the whole selection.
5. A pick timer: **開始計時** (start), **停止計時** (stop), and **時間到，跳過** (time's up, skip).
6. When done, press **儲存聯盟** (save alliances).

The audience screen can show the alliance selection screen with the current table; if a break countdown runs during selection it shrinks to the left side.

## Building the playoff schedule

Saving the alliances opens **建立聯盟賽賽程** (build the playoff schedule):

- **M1 開始時間** (M1 start): defaults to the next quarter hour.
- **每場間隔（分鐘）** (minutes between matches): default 9.
- **預定休息** (planned breaks): suggested as in Cheesy Arena: an 8-minute Field Break before rounds 2 and 3, and a 15-minute Awards Break before each of finals 1–3. Edit, delete or add as needed.

**建立賽圖與賽程** (build bracket and schedule) creates the bracket and puts the playoff matches into the schedule, activated at once for printing and display. Alliances fill into the bracket as results are posted.

**稍後再設定** (later) closes the window with the alliances already saved; open it again from **建立聯盟賽賽程** on the alliance selection page. Once built, the same button reads **重新設定聯盟賽時間** (reset playoff times). The bracket can only be regenerated before the first playoff match.

Event settings allow 2–8 alliances in single or double elimination. The bracket engine supports 2–16, using a separate 16-alliance template for each format with byes for smaller brackets. Playoff replays are numbered by play, as in Cheesy Arena.

## Break countdowns

Playoff breaks work like qualification breaks: the countdown starts when the previous result is posted. **The next match cannot start during the countdown**, but robots can connect meanwhile so the field is ready when the break ends. Press **結束休息** (end break) to start early.

The alliance selection and **休息時段** (Breaks) pages can also **開始休息** (start a break; optionally **不切換觀眾畫面**, without switching the audience screen), **+1 分**, **+5 分** and **結束休息**. Extending only lengthens the countdown; later match times do not move.

## Awards

**獎項** (Awards) in the side menu.

- Winner and Finalist awards are created automatically, one per team, once the playoffs finish and the result is posted.
- Add other awards one at a time: award name, winning team or person, then **儲存** (save).
- Saving an award creates two lower thirds (the award name and the winner); they update when the award changes.
- Winners stay out of public data until **上傳獎項** (upload awards). Press it after the event and the ceremony; press it again after any correction. The button only appears while a Scoreboard or TBA upload is enabled.

## Lower thirds

**字幕** (Lower thirds) in the side menu. Lower thirds overlay the bottom of the audience screen and can also be shown alone on a lower-third display, for example for streaming software. Each has a top and bottom line and can be reordered. Match control can also show or hide them directly.
