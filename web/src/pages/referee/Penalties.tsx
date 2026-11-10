import { useState, type FormEvent } from "react";
import { ApiError, apiGet, apiSend } from "../../api";
import { type AllianceName, type MatchState, type RuleCall } from "../../field";
import { Card } from "../../ui";
import { allianceLabels, canEditScore, teamsOf } from "./common";
import { usePanelQueue } from "./queue";
type SendScore = (body: Record<string, unknown>) => void;
const cardChoices = [
  { card: "", label: "清除" },
  { card: "yellow", label: "黃牌" },
  { card: "red", label: "紅牌" },
  { card: "dq", label: "DQ" },
];

/** Shared penalty control used by referee tablets. */
export function AlliancePenalties({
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

/** Shared penalty control used by referee tablets. */
export function FoulCounter({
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

/** Shared penalty control used by referee tablets. */
export function RuleCallForm({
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

/** Shared penalty control used by referee tablets. */
export function RuleCallList({
  match,
  queue,
  alliance,
}: {
  match: MatchState;
  queue: ReturnType<typeof usePanelQueue>;
  alliance?: AllianceName;
}) {
  const calls = (match.score.ruleCalls ?? []).filter((call) => !alliance || call.alliance === alliance);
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
      {calls.length === 0 && <p className="muted">尚無判罰</p>}
      {calls.map((call, index) => (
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
