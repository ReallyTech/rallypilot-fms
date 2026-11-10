import { useEffect, useRef, useState, type FormEvent } from "react";
import { ApiError, apiGet, apiSend, fieldCommand } from "../../api";
import { useField, type AllianceName, type MatchState, type RuleCall } from "../../field";
import { Card, ErrorText, useAction } from "../../ui";
import {
  ConfirmationStatus,
  ConnectionWarning,
  QueueStatus,
  allianceLabels,
  canEditScore,
  stageLabels,
  teamsOf,
} from "./common";
import { usePanelQueue } from "./queue";
import "./tablet.css";

type SendScore = (body: Record<string, unknown>) => void;

const alliances: AllianceName[] = ["red", "blue"];

const cardChoices = [
  { card: "", label: "清除" },
  { card: "yellow", label: "黃牌" },
  { card: "red", label: "紅牌" },
  { card: "dq", label: "DQ" },
];

/** The head referee's tablet: fouls, cards, the field stop and confirming the score. */
export function HeadRefereePage() {
  const { snapshot, match, connected } = useField();
  const queue = usePanelQueue();
  const emergency = useAction();
  const postedKey = usePostedResult(match);
  const send: SendScore = (body) => queue.enqueue(() => apiSend("POST", "/api/v1/match/score", body));

  return (
    <div className="referee-tablet">
      <ConnectionWarning connected={connected} />
      <Card title="場地安全">
        {/* Emergency stops act on the first press, like the physical buttons. */}
        <button
          className="tablet-estop"
          disabled={snapshot?.state !== "running"}
          onClick={() => void emergency.run(() => fieldCommand({ command: "field_estop" }))}
        >
          場地急停
        </button>
        <button
          className={snapshot?.fieldIO?.fieldReset ? "field-reset-on" : "secondary"}
          disabled={emergency.busy || !snapshot}
          aria-pressed={snapshot?.fieldIO?.fieldReset ?? false}
          onClick={() =>
            void emergency.run(() =>
              fieldCommand({ command: "field_reset", on: !snapshot?.fieldIO?.fieldReset }),
            )
          }
        >
          場地重置：{snapshot?.fieldIO?.fieldReset ? "開" : "關"}
        </button>
        <ErrorText>{emergency.error}</ErrorText>
        {snapshot?.fieldEStop && <p role="alert">場地已急停</p>}
        <div className="tablet-grid">
          {snapshot?.stations
            .filter((station) => station.team !== 0)
            .map((station) => (
              <p key={station.station}>
                {station.station}・{station.team}：{station.bypass ? "Bypass" : "未 Bypass"}
                {station.eStop && "・E-stop"}
                {station.aStop && "・A-stop"}
                {station.refereeEStop && "・裁判急停"}
                {snapshot.state === "running" && (
                  <>
                    <button
                      disabled={emergency.busy}
                      aria-pressed={station.bypass}
                      onClick={() => {
                        if (!station.bypass || window.confirm(`恢復啟用 ${station.station}？`))
                          void emergency.run(() =>
                            fieldCommand({
                              command: "set_bypass",
                              station: station.station,
                              bypass: !station.bypass,
                            }),
                          );
                      }}
                    >
                      Bypass {station.station}：{station.bypass ? "開" : "關"}
                    </button>
                    <button
                      disabled={emergency.busy || station.eStop}
                      onClick={() => {
                        if (window.confirm(`確定急停 ${station.station}？`))
                          void emergency.run(() =>
                            fieldCommand({ command: "estop", station: station.station }),
                          );
                      }}
                    >
                      E-stop {station.station}
                    </button>
                  </>
                )}
              </p>
            ))}
        </div>
      </Card>
      <QueueStatus queue={queue} />
      {postedKey && (
        <p role="status" className="tablet-confirmed">
          成績已公布：{postedKey}
        </p>
      )}
      {!match?.match ? (
        <Card title="等待比賽">
          <p>尚未載入比賽。</p>
        </Card>
      ) : (
        <>
          <Card title={match.match.label}>
            <p>{stageLabels[match.stage]}</p>
            <div className="tablet-scoreline">
              紅方 {match.score.red.score} : {match.score.blue.score} 藍方
            </div>
            <ConfirmationStatus score={match.score} />
            <button
              disabled={match.stage !== "review" || match.score.confirmed}
              onClick={() => queue.enqueue(() => apiSend("POST", "/api/v1/match/confirm"))}
            >
              確認分數
            </button>
            {match.stage === "finished" && <p>測試賽不提交成績，也不需要確認。</p>}
          </Card>
          {match.score.open ? (
            <>
              <div className="tablet-grid">
                {alliances.map((alliance) => (
                  <AlliancePenalties key={alliance} alliance={alliance} match={match} send={send} />
                ))}
              </div>
              {match.score.ruleModule && <RuleCallList match={match} queue={queue} />}
            </>
          ) : (
            <p>等待開放下一場比賽計分。</p>
          )}
        </>
      )}
    </div>
  );
}

/** Returns a match's key once its result is public. Only a public result proves posting: discarding also ends the stage. */
function usePostedResult(match: MatchState | undefined): string {
  const committedKey = useRef("");
  const [postedKey, setPostedKey] = useState("");
  const stage = match?.stage;
  const matchKey = match?.score.matchKey;

  useEffect(() => {
    let current = true;
    if (stage === "committed") {
      committedKey.current = matchKey ?? "";
    }
    if (stage === "none" && committedKey.current) {
      const key = committedKey.current;
      committedKey.current = "";
      apiGet(`/api/v1/matches/${encodeURIComponent(key)}/result`)
        .then(() => {
          if (current) {
            setPostedKey(key);
          }
        })
        .catch(() => undefined);
    }
    if (stage && stage !== "none") {
      setPostedKey("");
    }
    return () => {
      current = false;
    };
  }, [stage, matchKey]);

  return postedKey;
}

function AlliancePenalties({
  alliance,
  match,
  send,
}: {
  alliance: AllianceName;
  match: MatchState;
  send: SendScore;
}) {
  const score = match.score;
  const teams = teamsOf(match, alliance);
  const totals = score[alliance];
  return (
    <Card title={allianceLabels[alliance]}>
      <fieldset className={`alliance-${alliance}`} disabled={!canEditScore(match)}>
        <FoulCounter
          label="一般犯規"
          count={score.fouls[alliance].minor}
          onChange={(delta) => send({ command: "adjust_foul", alliance, major: false, delta })}
        />
        <FoulCounter
          label="重大犯規"
          count={score.fouls[alliance].major}
          onChange={(delta) => send({ command: "adjust_foul", alliance, major: true, delta })}
        />
        {score.ruleModule && <RuleCallForm alliance={alliance} teams={teams} send={send} />}
        {teams
          .filter((team) => team !== 0)
          .map((team) => {
            // A second yellow becomes red on the server, so this always shows its answer.
            const currentCard = score.cards[String(team)] ?? "";
            return (
              <section className="tablet-section" key={team}>
                <h3>
                  {team}・{cardChoices.find(({ card }) => card === currentCard)?.label ?? currentCard}
                </h3>
                <div className="tablet-buttons">
                  {cardChoices.map(({ card, label }) => (
                    <button
                      key={card}
                      className="secondary"
                      aria-pressed={currentCard === card}
                      onClick={() => send({ command: "set_card", team, card })}
                    >
                      {label}
                    </button>
                  ))}
                </div>
              </section>
            );
          })}
      </fieldset>
      <p>
        獎勵 RP：{totals.bonusRP}
        {totals.noBonusRP && "・已被取消獎勵 RP"}
      </p>
    </Card>
  );
}

function FoulCounter({
  label,
  count,
  onChange,
}: {
  label: string;
  count: number;
  onChange: (delta: number) => void;
}) {
  return (
    <section className="tablet-section">
      <h3>
        {label}：{count}
      </h3>
      <div className="tablet-buttons">
        <button
          className="secondary"
          disabled={count === 0}
          aria-label={`${label}減一`}
          onClick={() => onChange(-1)}
        >
          −
        </button>
        <button className="secondary" aria-label={`${label}加一`} onClick={() => onChange(1)}>
          ＋
        </button>
      </div>
    </section>
  );
}

function RuleCallForm({
  alliance,
  teams,
  send,
}: {
  alliance: AllianceName;
  teams: number[];
  send: SendScore;
}) {
  const [rule, setRule] = useState("");
  const [team, setTeam] = useState(0);
  const [major, setMajor] = useState(false);

  function submit(event: FormEvent) {
    event.preventDefault();
    // The server matches rule numbers exactly, and they are written in capitals.
    const number = rule.trim().toUpperCase();
    if (number) {
      send({ command: "add_rule_call", alliance, rule: number, major, ...(team ? { team } : {}) });
      setRule("");
    }
  }

  return (
    <form className="tablet-section" onSubmit={submit}>
      <label>
        規則編號
        <input required value={rule} placeholder="G401" onChange={(event) => setRule(event.target.value)} />
      </label>
      <div className="tablet-buttons">
        <button type="button" className="secondary" aria-pressed={team === 0} onClick={() => setTeam(0)}>
          未指定隊伍
        </button>
        {teams
          .filter((number) => number !== 0)
          .map((number) => (
            <button
              type="button"
              className="secondary"
              key={number}
              aria-pressed={team === number}
              onClick={() => setTeam(number)}
            >
              {number}
            </button>
          ))}
      </div>
      <div className="tablet-buttons">
        <button type="button" className="secondary" aria-pressed={!major} onClick={() => setMajor(false)}>
          一般
        </button>
        <button type="button" className="secondary" aria-pressed={major} onClick={() => setMajor(true)}>
          重大
        </button>
      </div>
      <button>新增規則判罰</button>
    </form>
  );
}

function sameCall(left: RuleCall, right: RuleCall): boolean {
  return (
    left.alliance === right.alliance &&
    left.rule === right.rule &&
    left.team === right.team &&
    left.major === right.major
  );
}

function RuleCallList({ match, queue }: { match: MatchState; queue: ReturnType<typeof usePanelQueue> }) {
  // Removal goes by position, which another tablet may have shifted, so the position
  // is looked up again just before sending.
  function remove(call: RuleCall) {
    queue.enqueue(async () => {
      const current = await apiGet<MatchState>("/api/v1/match/state");
      if (current.score.matchKey !== match.score.matchKey || current.playNumber !== match.playNumber) {
        throw new ApiError(409, "比賽已切換，未移除判罰");
      }
      const index = (current.score.ruleCalls ?? []).findIndex((candidate) => sameCall(candidate, call));
      if (index < 0) {
        throw new ApiError(409, "此判罰已被移除");
      }
      await apiSend("POST", "/api/v1/match/score", { command: "remove_rule_call", index });
    });
  }

  return (
    <Card title="規則判罰紀錄">
      {(match.score.ruleCalls ?? []).length === 0 && <p className="muted">尚無判罰</p>}
      {(match.score.ruleCalls ?? []).map((call, index) => (
        <div className="tablet-section" key={`${index}-${call.rule}`}>
          <span>
            {allianceLabels[call.alliance]} {call.team || ""}・{call.rule}・{call.major ? "重大" : "一般"}
          </span>
          <button className="secondary" disabled={!canEditScore(match)} onClick={() => remove(call)}>
            移除
          </button>
        </div>
      ))}
    </Card>
  );
}
