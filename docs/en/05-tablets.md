# 5. Field tablets

There are four kinds of field tablet, all under **面板** (Panels) in the side menu. Each person signs in with their own account, and tablet pages use the full screen width.

| Tablet | Address | Roles |
|---|---|---|
| 主裁判 Head referee | `/referee/head` | Head referee |
| 裁判 Referee | `/referee/fouls` | Referee, head referee, scorekeeper |
| 紅記分員 Red scorer | `/referee/scoring/red` | Scorer, head referee, scorekeeper |
| 藍記分員 Blue scorer | `/referee/scoring/blue` | Scorer, head referee, scorekeeper |

Administrators can access all four tablets. Every tablet has a banner with the current match and state. If the live connection drops it says so ("即時連線中斷，數字可能已過時。請恢復連線後核對分數。", the connection dropped: check the numbers once it is back).

## Scorer

Two halves (2026 REBUILT):

- **Left: Tower.** One button per team; tap to cycle. Auto: none / level 1. Endgame: none / level 1 / level 2 / level 3.
- **Right: HUB.** The current shift in large type and whether this alliance's hub is active, with −/+ for auto fuel and teleop fuel below.

After the match press **送出記分** (submit). It is only enabled after the match, shows "已送出" (submitted) once pressed, and resets when the next match starts.

An alliance may have several scorer tablets, for example two people counting different areas. Match control shows progress such as "記分平板：紅 1/2・藍 1/2". **Every connected scorer tablet must submit** before the scorekeeper can commit directly; a tablet that disconnects is no longer waited for. If someone never submits, the scorekeeper can still commit after confirming; see [chapter 4](04-running-matches.md#when-a-scorer-or-the-head-referee-has-walked-away).

In the generic season (total score only) the scorer tablet just has "設定總分" (set total).

Scorers may also record a foul, but cannot edit or delete fouls or give cards.

## Referee

- **新增犯規** (add foul): tap the red or blue button first to record it; the team and rule number can be filled in later. Tap a foul to switch between 一般 (minor) and 重大 (major).
- Each foul is one row, with an optional rule number and a delete button.
- The scorer tablet's foul dialog shows counts such as "一般・我記 N / 全部 M" (minor: mine N / all M); the referee tablet shows the shared foul list.

Referees do not submit.

## Head referee

- **Left**: each team's card (tap to cycle: none → yellow → red → DQ), bypass for the six stations, and each scorer tablet's submit status. **場地急停** (field E-stop) is at the bottom left.
- **Bottom right**: the two field lights (scoring, field reset) and the **確認** (confirm) button, kept apart from the E-stop.

The head referee presses **確認** after checking every score. It is enabled only after the match. Any later change to the score clears the confirmation and it must be confirmed again (automatic sensor counts do not clear it).

## How scores are kept

During a match the score lives only in memory; when the match ends normally it is saved as a draft. If the FMS restarts during review the draft is restored and scorers and the head referee carry on. Until the result is posted, the audience and public APIs see only the score as the match ended, not changes made during review.
