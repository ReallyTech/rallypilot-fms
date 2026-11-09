import { useState } from "react";
import { apiSend, type User } from "../../api";
import type { AllianceName, MatchState } from "../../field";
import { seasonScreens } from "../../seasons";
import { Card, ErrorText, can, useAction } from "../../ui";

const stageLabels: Record<string, string> = {
  playing: "比賽中或待開賽",
  review: "審核中",
  committed: "已提交，待公布",
  finished: "測試賽結束",
};

const alliances: AllianceName[] = ["red", "blue"];

/** The score of the loaded match. Fouls and cards are the core's; the rest is the game's. */
export function ScorePanel({ user, state }: { user: User | null; state: MatchState }) {
  const { error, busy, run } = useAction();
  const canScore = can(user, "referee", "head_ref", "scorekeeper", "fta");
  const editable = canScore && (state.stage === "playing" || state.stage === "review" || state.stage === "finished");
  const send = (body: Record<string, unknown>) => run(() => apiSend("POST", "/api/v1/match/score", body));
  const live = state.score;
  const screens = seasonScreens(live.seasonId);

  return (
    <Card
      title={
        <>
          {state.match?.label}
          {state.playNumber && state.playNumber > 1 ? `（第 ${state.playNumber} 次）` : ""}
          <span className="badge">{stageLabels[state.stage] ?? state.stage}</span>
        </>
      }
    >
      <div className="alliances">
        {alliances.map((alliance, side) => {
          const totals = live[alliance];
          const teams = (state.match?.teams ?? []).slice(side * 3, side * 3 + 3);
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
                    <FoulCounter
                      label="Minor 犯規"
                      count={fouls.minor}
                      busy={busy}
                      onChange={(delta) => send({ command: "adjust_foul", alliance, major: false, delta })}
                    />
                    <FoulCounter
                      label="Major 犯規"
                      count={fouls.major}
                      busy={busy}
                      onChange={(delta) => send({ command: "adjust_foul", alliance, major: true, delta })}
                    />
                  </div>
                  {live.ruleModule && <RuleCalls live={state} alliance={alliance} busy={busy} send={send} />}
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

      <ErrorText>{error}</ErrorText>
    </Card>
  );
}

function FoulCounter({
  label,
  count,
  busy,
  onChange,
}: {
  label: string;
  count: number;
  busy: boolean;
  onChange: (delta: number) => void;
}) {
  return (
    <span className="fuel">
      <span>{label}</span>
      <strong>{count}</strong>
      <button className="secondary small" disabled={busy || count === 0} onClick={() => onChange(-1)}>
        −
      </button>
      <button className="secondary small" disabled={busy} onClick={() => onChange(1)}>
        ＋
      </button>
    </span>
  );
}

/** The optional rule module: fouls on record with their rule numbers. */
function RuleCalls({
  live,
  alliance,
  busy,
  send,
}: {
  live: MatchState;
  alliance: AllianceName;
  busy: boolean;
  send: (body: Record<string, unknown>) => void;
}) {
  const [rule, setRule] = useState("");
  return (
    <div className="actions">
      <input
        aria-label="規則編號"
        placeholder="規則編號，如 G206"
        value={rule}
        onChange={(e) => setRule(e.target.value)}
      />
      <button
        className="secondary small"
        disabled={busy || !rule}
        onClick={() => send({ command: "add_rule_call", alliance, major: false, rule })}
      >
        記 Minor
      </button>
      <button
        className="secondary small"
        disabled={busy || !rule}
        onClick={() => send({ command: "add_rule_call", alliance, major: true, rule })}
      >
        記 Major
      </button>
      {(live.score.ruleCalls ?? []).map(
        (call, index) =>
          call.alliance === alliance && (
            <button
              key={index}
              className="secondary small"
              disabled={busy}
              title="移除"
              onClick={() => send({ command: "remove_rule_call", index })}
            >
              ✕ {call.rule}
              {call.major ? "（Major）" : ""}
            </button>
          ),
      )}
    </div>
  );
}

export function ResultActions({ user, state }: { user: User | null; state: MatchState }) {
  const { error, busy, run } = useAction();
  const [note, setNote] = useState("");
  const keeper = can(user, "scorekeeper");
  const confirmed = state.score.confirmed;
  const needsNote = Object.values(state.score.cards).some((card) => Boolean(card));

  if (state.stage !== "review" && state.stage !== "committed") {
    return null;
  }
  return (
    <div className="actions">
      {state.stage === "review" && (
        <>
          <span className={confirmed ? "badge ok" : "badge warn"}>
            {confirmed ? `主裁判已確認（${state.score.confirmedBy}）` : "等待主裁判確認"}
          </span>
          {can(user, "head_ref") && !confirmed && (
            <button disabled={busy} onClick={() => run(() => apiSend("POST", "/api/v1/match/confirm"))}>
              確認分數
            </button>
          )}
          {keeper && (
            <>
              {!confirmed && <span>等待主裁判確認，尚不能提交。</span>}
              {needsNote && !note.trim() && <span>判牌後必須填寫備註。</span>}
              <input
                aria-label="提交備註"
                placeholder={needsNote ? "有判牌，必須填寫備註" : "備註（選填）"}
                value={note}
                onChange={(e) => setNote(e.target.value)}
              />
              <button
                disabled={busy || !confirmed || (needsNote && !note.trim())}
                onClick={() => run(() => apiSend("POST", "/api/v1/match/commit", { note }))}
              >
                提交成績
              </button>
            </>
          )}
        </>
      )}
      {keeper && state.stage === "committed" && (
        <>
          <button disabled={busy} onClick={() => run(() => apiSend("POST", "/api/v1/match/post"))}>
            公布成績
          </button>
          <button
            className="secondary"
            disabled={busy}
            onClick={() => run(() => apiSend("POST", "/api/v1/match/post?display=false"))}
          >
            公布但不顯示
          </button>
        </>
      )}
      {keeper && (
        <button
          className="secondary"
          disabled={busy}
          onClick={() => {
            if (window.confirm("確定要放棄這場成績？之後需要重賽。")) {
              void run(() => apiSend("POST", "/api/v1/match/discard"));
            }
          }}
        >
          放棄
        </button>
      )}
      <ErrorText>{error}</ErrorText>
    </div>
  );
}
