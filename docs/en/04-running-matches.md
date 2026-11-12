# 4. Running matches

**比賽控制** (Match control) in the side menu. The match list is on the left (tabs 練習 practice / 資格 qualification / 聯盟賽 playoffs); on the right are the score strip, the red and blue station boxes, and all match buttons together below them.

Match list colours: a red or blue fill means that alliance won, green a tie, yellow the match on the field.

## One match, step by step

1. **Load**: press **載入** in the match list. After a result is posted, the next match loads by itself. A match that already has a result shows **重賽** (replay) instead and asks first.
2. **Check stations**: each station shows DS, Radio, robot and bypass. Bypass absent teams with **BYP**, or use **全部 Bypass** (bypass all).
3. **Prestart**: sets up the field network and checks devices. If it is blocked, the reasons and stations are listed. **取消 Prestart** goes back to before Prestart; after a network error, **重設網路** (reset network) tries again.
4. **開始比賽** (start match): enabled only when every start condition holds. It is refused while a break countdown runs.
5. **During the match**: when it ends, the final score stays up for a few seconds (default 3), then the audience screen blanks and the match goes to review.
6. **Review**: scorers score on their tablets and press **送出記分** (submit); the head referee checks and presses **確認** (confirm). Match control's review row shows "主裁判已確認" (head referee confirmed) and "記分平板：紅 2/2・藍 2/2" (tablets submitted).
7. **提交並公布** (commit and post): the result becomes official, rankings update, the audience screen shows results and uploads start.

**公布但不顯示** (post without showing) also updates rankings and uploads but leaves the audience screen as it is.

### When a scorer or the head referee has walked away

Sometimes a scorer has already left for their next job and their tablet never submitted. Pressing **提交並公布** while a tablet has not submitted or the head referee has not confirmed opens a confirmation listing what is missing, for example:

> 以下還沒完成：
> ・紅方記分平板只有 0／1 台送出 (only 0 of 1 red tablets submitted)
> ・主裁判尚未確認分數 (the head referee has not confirmed)

Cancel to keep waiting, or OK to commit and post without them. The audit log records this commit as `match.commit_without_all` with what was missing, and a result the head referee never confirmed keeps no confirmer.

If cards were given, **提交備註** (a commit note) is required.

## Changing teams

Practice, test and playoff lineups can be changed before Prestart: edit the team numbers on the stations and press **替換隊伍** (replace teams). Qualification lineups come from the schedule and cannot change. Bringing a backup team from outside the alliance into a playoff match asks first; once a backup plays it joins the alliance, and the team it replaced stays a member and may return. The number of backups is limited by the backup limit in the event settings.

## Test matches

**載入測試賽** (load a test match) is off the schedule, for testing the field or letting teams drive. Any teams may be entered; a test match has no result to commit and does not count towards cycle times.

## Abort, E-stop and reset

- **中止比賽** (abort): ends the match at once and disables every robot; it does not go to review. Afterwards press **重設場地** (reset field) to return to before Prestart and replay the match.
- **場地急停** (field E-stop): latches every station's E-stop and ends the match.
- **捨棄成績** (discard): a result in review, or committed but not posted, can be discarded; the match must then be replayed.

If the FMS crashes or loses power mid-match, that match is not kept after the restart and must be replayed; for fairness it never resumes partway. A crash during review returns to review with the score intact.

## Field lights

- **燈號：計分中** (scoring): tells field volunteers scoring is still in progress and not to enter.
- **燈號：可重置** (field reset): tells field volunteers they may enter and reset the field.

Both are only available between matches and only one can be on at a time. The head referee's tablet has the same two buttons.

## Cycle time

Below the buttons:

- Left: the last cycle, e.g. "上一場週期 7:42（比預定慢 0:42）" (last cycle 7:42, 0:42 slower than scheduled).
- Right: "目前準時" (on time), "目前落後 N 分鐘" (N minutes late) or "目前提早 N 分鐘" (N minutes early). Within 2.5 minutes counts as on time.

A cycle is not counted when the scheduled gap exceeds 15 minutes (lunch, for example), nor for test matches and replays. Cycle times live in memory only; after a restart, two matches must run before they show again. The queueing display shows the same late or early status in English.

## Match review

**比賽審查** (Match review), for scorekeepers and administrators: choose a match on the left to see its result, play history and change log on the right.

A posted result can be corrected with **更正官方成績** (correct the official result). A **修改原因** (reason) is required; rankings and uploads update on save, and the change log records who changed what and when.

## Field monitor

**場地監控** (Field monitor), for FTAs and administrators, lists each station's links, battery voltage, trip time and lost packets to spot a struggling robot during a match. After the match, **比賽記錄** (match logs) has the full timeline; see [chapter 9](09-recovery.md).
