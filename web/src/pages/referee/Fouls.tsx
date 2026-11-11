import { useEffect, useState } from "react";
import type { AllianceName, Foul, MatchState } from "../../field";
import { allianceLabels, teamsOf } from "./common";
import "./tablet.css";

type SendScore = (body: Record<string, unknown>) => void;

/** The order Cheesy Arena's referee panel puts its four foul buttons in. */
const foulButtons: { alliance: AllianceName; major: boolean }[] = [
  { alliance: "blue", major: false },
  { alliance: "blue", major: true },
  { alliance: "red", major: false },
  { alliance: "red", major: true },
];

/** The four buttons that each put one foul on the list. */
export function FoulButtons({
  send,
  disabled,
  caption,
}: {
  send: SendScore;
  disabled?: boolean;
  /** Extra text under each button, such as how many fouls of that kind there are. */
  caption?: (alliance: AllianceName, major: boolean) => string;
}) {
  return (
    <div className="foul-buttons">
      {foulButtons.map(({ alliance, major }) => (
        <button
          key={`${alliance}-${major}`}
          type="button"
          className={`foul-button ${alliance}`}
          disabled={disabled}
          onClick={() => send({ command: "add_foul", alliance, major })}
        >
          {allianceLabels[alliance]}
          <small>{caption ? caption(alliance, major) : major ? "重大" : "一般"}</small>
        </button>
      ))}
    </div>
  );
}

/** Every foul called this match, one editable row each, newest last. */
export function FoulList({
  match,
  send,
  editable,
}: {
  match: MatchState;
  send: SendScore;
  editable: boolean;
}) {
  const fouls = match.score.foulList ?? [];
  if (fouls.length === 0) {
    return <p className="foul-empty">尚無犯規</p>;
  }
  // Fouls are numbered within their alliance, the way referees count them.
  const numbers = { red: 0, blue: 0 };
  return (
    <div className="foul-list">
      {fouls.map((foul) => {
        numbers[foul.alliance]++;
        return (
          <FoulRow
            key={foul.id}
            foul={foul}
            number={numbers[foul.alliance]}
            teams={teamsOf(match, foul.alliance).filter((team) => team !== 0)}
            ruleModule={match.score.ruleModule}
            editable={editable}
            send={send}
          />
        );
      })}
    </div>
  );
}

function FoulRow({
  foul,
  number,
  teams,
  ruleModule,
  editable,
  send,
}: {
  foul: Foul;
  number: number;
  teams: number[];
  ruleModule: boolean;
  editable: boolean;
  send: SendScore;
}) {
  // Quick taps build on the last tap rather than on the server's slower answer.
  const [major, setMajor] = useState(foul.major);
  const [team, setTeam] = useState(foul.team ?? 0);
  const [rule, setRule] = useState(foul.rule ?? "");
  useEffect(() => setMajor(foul.major), [foul.major]);
  useEffect(() => setTeam(foul.team ?? 0), [foul.team]);
  useEffect(() => setRule(foul.rule ?? ""), [foul.rule]);

  function update(change: { major?: boolean; team?: number; rule?: string }) {
    const next = { major, team, rule: rule.trim().toUpperCase(), ...change };
    setMajor(next.major);
    setTeam(next.team);
    setRule(next.rule);
    send({ command: "update_foul", foulId: foul.id, major: next.major, team: next.team, rule: next.rule });
  }

  function saveRule() {
    const typed = rule.trim().toUpperCase();
    if (typed !== (foul.rule ?? "")) update({ rule: typed });
  }

  return (
    <div className={`foul-row ${foul.alliance}`}>
      <span className="foul-number">{number}</span>
      <button
        type="button"
        className={major ? "foul-kind major" : "foul-kind"}
        disabled={!editable}
        aria-label={`${allianceLabels[foul.alliance]}第 ${number} 筆犯規：${major ? "重大" : "一般"}，按一下切換`}
        onClick={() => update({ major: !major })}
      >
        {major ? "重大" : "一般"}
      </button>
      <div className="foul-teams">
        {teams.map((number) => (
          <button
            key={number}
            type="button"
            aria-pressed={team === number}
            disabled={!editable}
            onClick={() => update({ team: team === number ? 0 : number })}
          >
            {number}
          </button>
        ))}
      </div>
      {ruleModule ? (
        <input
          className="foul-rule"
          aria-label="規則編號"
          placeholder="規則（可不填）"
          maxLength={16}
          value={rule}
          disabled={!editable}
          onChange={(event) => setRule(event.target.value)}
          onBlur={saveRule}
          onKeyDown={(event) => {
            if (event.key === "Enter") event.currentTarget.blur();
          }}
        />
      ) : (
        <span />
      )}
      <button
        type="button"
        className="foul-delete"
        disabled={!editable}
        onClick={() => send({ command: "remove_foul", foulId: foul.id })}
      >
        刪除
      </button>
    </div>
  );
}
