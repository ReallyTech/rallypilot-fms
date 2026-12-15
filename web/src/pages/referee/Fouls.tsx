import { useEffect, useState } from "react";
import type { AllianceName, Foul, MatchState } from "../../field";
import { allianceLabels, teamsOf } from "./common";
import "./tablet.css";

type SendScore = (body: Record<string, unknown>) => void;

/** A rule a referee can call, from the season's rule list. */
interface SeasonRule {
  number: string;
  severity: "minor" | "major" | "either";
  summary: string;
}

const severityLabels: Record<SeasonRule["severity"], string> = { minor: "一般", major: "重大", either: "一般或重大" };

/** Every season's rule list, fetched once for the whole console. */
let seasonRules: Promise<Record<string, SeasonRule[]>> | undefined;

function loadSeasonRules(): Promise<Record<string, SeasonRule[]>> {
  seasonRules ??= fetch("/api/v1/seasons")
    .then((response) => response.json() as Promise<{ seasons: { info: { id: string }; rules?: SeasonRule[] }[] }>)
    .then(({ seasons }) => Object.fromEntries(seasons.map((season) => [season.info.id, season.rules ?? []])))
    .catch(() => {
      seasonRules = undefined;
      return {};
    });
  return seasonRules;
}

/** The rules of the match's season, empty until they arrive. */
function useSeasonRules(seasonId: string | undefined): SeasonRule[] {
  const [rules, setRules] = useState<SeasonRule[]>([]);
  useEffect(() => {
    let current = true;
    void loadSeasonRules().then((bySeason) => {
      if (current) setRules(bySeason[seasonId ?? ""] ?? []);
    });
    return () => {
      current = false;
    };
  }, [seasonId]);
  return rules;
}

/** The four buttons that each put one foul on the list, each alliance on its own side of the field. */
export function FoulButtons({
  sides,
  send,
  disabled,
  caption,
}: {
  /** The alliances left to right. */
  sides: AllianceName[];
  send: SendScore;
  disabled?: boolean;
  /** Extra text under each button, such as how many fouls of that kind there are. */
  caption?: (alliance: AllianceName, major: boolean) => string;
}) {
  const foulButtons = sides.flatMap((alliance) => [
    { alliance, major: false },
    { alliance, major: true },
  ]);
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
          {allianceLabels[alliance]}犯規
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
  const rules = useSeasonRules(match.score.seasonId);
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
            rules={match.score.ruleModule ? rules : []}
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
  rules,
  editable,
  send,
}: {
  foul: Foul;
  number: number;
  teams: number[];
  /** The season's rules, or none when the event does not record rules. */
  rules: SeasonRule[];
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
    const next = { major, team, rule, ...change };
    setMajor(next.major);
    setTeam(next.team);
    setRule(next.rule);
    send({ command: "update_foul", foulId: foul.id, major: next.major, team: next.team, rule: next.rule });
  }

  // Picking a rule sets minor or major by the rule; the button still changes it.
  function pickRule(number: string) {
    const severity = rules.find((candidate) => candidate.number === number)?.severity;
    update({ rule: number, major: severity === "major" ? true : severity === "minor" ? false : major });
  }

  // A rule saved before the list had it stays pickable rather than vanishing.
  const unlisted = rule !== "" && !rules.some((candidate) => candidate.number === rule);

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
      {rules.length > 0 ? (
        <select
          className="foul-rule"
          aria-label="規則"
          value={rule}
          disabled={!editable}
          onChange={(event) => pickRule(event.target.value)}
        >
          <option value="">規則（可不選）</option>
          {unlisted && <option value={rule}>{rule}</option>}
          {rules.map((candidate) => (
            <option key={candidate.number} value={candidate.number}>
              {candidate.number} {candidate.summary}（{severityLabels[candidate.severity]}）
            </option>
          ))}
        </select>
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
      {foul.calledBy && <small className="foul-call">{callText(foul)}</small>}
    </div>
  );
}

/** Who called a foul and when, such as "ux-referee・1:24" or "ux-referee・賽後". */
function callText(foul: Foul): string {
  const when =
    foul.matchSec === undefined
      ? "賽後"
      : `${Math.floor(foul.matchSec / 60)}:${String(foul.matchSec % 60).padStart(2, "0")}`;
  return `${foul.calledBy}・${when}`;
}
