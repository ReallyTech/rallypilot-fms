import { apiSend, type User } from "../../api";
import { useField, type AllianceName, type MatchState } from "../../field";
import { useRedOnLeft } from "../../displays/data";
import { seasonScreens } from "../../seasons";
import { Card, ErrorText, can, useAction } from "../../ui";
import { FoulList } from "../referee/Fouls";
import { BeforeStartHint, beforeStart } from "../referee/common";
import { matchName } from "../../matchName";

const stageLabels: Record<string, string> = {
  playing: "比賽中或待開賽",
  review: "審核中",
  committed: "已提交，待公布",
  finished: "測試賽結束",
};


/** The score of the loaded match. Fouls and cards are the core's; the rest is the game's. */
export function ScorePanel({ user, state }: { user: User | null; state: MatchState }) {
  const { error, busy, run } = useAction();
  const canScore = can(user, "referee", "head_ref", "scorekeeper", "fta");
  const { snapshot } = useField();
  // Nothing scores before the start, and the head referee's confirmation locks
  // the numbers until it is withdrawn.
  const editable =
    canScore &&
    !state.score.confirmed &&
    !beforeStart(state, snapshot) &&
    (state.stage === "playing" || state.stage === "review" || state.stage === "finished");
  const send = (body: Record<string, unknown>) => run(() => apiSend("POST", "/api/v1/match/score", body));
  const live = state.score;
  const screens = seasonScreens(live.seasonId);
  // The same left and right as the alliance boxes above, as seen from the scoring table.
  const alliances: AllianceName[] = useRedOnLeft() ? ["red", "blue"] : ["blue", "red"];

  return (
    <Card
      title={
        <>
          {state.match && matchName(state.match)}
          {state.playNumber && state.playNumber > 1 ? `（第 ${state.playNumber} 次）` : ""}
          <span className="badge">
            {state.stage === "review" && live.confirmed ? "主裁判已確認・不能修改" : (stageLabels[state.stage] ?? state.stage)}
          </span>
        </>
      }
    >
      <BeforeStartHint match={state} snapshot={snapshot} />
      <div className="alliances">
        {alliances.map((alliance) => {
          const totals = live[alliance];
          const firstStation = alliance === "red" ? 0 : 3;
          const teams = (state.match?.teams ?? []).slice(firstStation, firstStation + 3);
          const fouls = live.fouls[alliance];
          return (
            <div key={alliance} className={`alliance ${alliance}`}>
              <div className="score">{totals.score}</div>
              <div className="muted">
                {screens?.summary(totals)}
                {totals.disqualified && "・判負"}
              </div>
              {editable && live.state != null && screens && (
                <>
                  <screens.ScoreInputs
                    alliance={alliance}
                    score={live}
                    teams={teams}
                    busy={busy}
                    send={(command, args) => send({ command, alliance, args })}
                  />
                  <div className="actions">
                    <span>
                      犯規：一般 {fouls.minor}・重大 {fouls.major}
                    </span>
                    <button
                      className="secondary small"
                      disabled={busy}
                      onClick={() => send({ command: "add_foul", alliance, major: false })}
                    >
                      ＋一般
                    </button>
                    <button
                      className="secondary small"
                      disabled={busy}
                      onClick={() => send({ command: "add_foul", alliance, major: true })}
                    >
                      ＋重大
                    </button>
                  </div>
                  <div className="actions">
                    {teams.map(
                      (team) =>
                        team !== 0 && (
                          <label key={team}>
                            {team} 牌
                            <select
                              value={live.cards[String(team)] ?? ""}
                              disabled={busy}
                              onChange={(e) => send({ command: "set_card", team, card: e.target.value })}
                            >
                              <option value="">無</option>
                              <option value="yellow">黃牌</option>
                              <option value="red">紅牌</option>
                              <option value="dq">DQ</option>
                            </select>
                          </label>
                        ),
                    )}
                  </div>
                </>
              )}
            </div>
          );
        })}
      </div>

      {editable && (live.foulList?.length ?? 0) > 0 && (
        <details>
          <summary>犯規清單（{live.foulList?.length} 筆）</summary>
          <FoulList match={state} send={send} editable={!busy} />
        </details>
      )}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}
