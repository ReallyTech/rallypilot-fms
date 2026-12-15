import { useEffect, useRef, useState } from "react";
import { apiGet, apiSend, fieldCommand, type User } from "../../api";
import { useField } from "../../field";
import { tiebreakText } from "../../playoffOutcome";
import { SideScores, useAllianceSides } from "../../sides";
import { askConfirm, ErrorText, can, useAction } from "../../ui";
import { matchName } from "../../matchName";

interface ScheduledMatch {
  key: string;
  type: string;
  label: string;
  teams: number[];
  scheduledTime?: number;
  hidden?: boolean;
  winner?: string;
  tiebreakReason?: string;
  redSeed?: number;
  blueSeed?: number;
  number?: number;
}

/** The private listing adds each match's latest score, for operators who may see it. */
interface ReviewedMatch extends ScheduledMatch {
  latest?: { totals: { red: { score: number }; blue: { score: number } } };
}

const matchTypeTabs = [
  { type: "practice", label: "練習" },
  { type: "qualification", label: "資格" },
  { type: "playoff", label: "聯盟賽" },
];

const winnerRowClasses: Record<string, string> = { red: "won-red", blue: "won-blue", tie: "tied" };

/** The schedule beside the field, as Cheesy Arena shows it: finished matches coloured by result. */
export function MatchListPanel({ user }: { user: User | null }) {
  const { match, snapshot, resultsVersion } = useField();
  const stage = match?.stage ?? "none";
  const loadedKey = match?.match?.key;
  const canRun = can(user, "scorekeeper", "fta");
  const canSeeScores = can(user, "scorekeeper", "fta", "head_ref");
  const matches = useScheduledMatches(canSeeScores, resultsVersion);
  const loadedType = matches.find((entry) => entry.key === loadedKey)?.type;
  const [chosenType, setChosenType] = useState<string | null>(null);
  const shownType = chosenType ?? loadedType ?? firstUnfinishedType(matches);
  const { error, busy, run } = useAction();
  const { sides } = useAllianceSides(false);
  // A match not yet started can give way to another, so a wrong load or a replay
  // never waits for it; a played match waits for its result to post or be discarded.
  const canLoad =
    canRun &&
    (stage === "none" || stage === "finished" || (stage === "playing" && snapshot?.state !== "running"));

  const shown = matches
    .filter((entry) => entry.type === shownType && !entry.hidden)
    .sort((first, second) => (first.number ?? 0) - (second.number ?? 0));
  const finishedCount = matches.filter((entry) => entry.type === shownType && entry.winner).length;
  // The list keeps the match on the field in view, or else the next one to play.
  const focusKey = shown.find((entry) => entry.key === loadedKey)?.key ?? shown.find((entry) => !entry.winner)?.key;
  const scroller = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const container = scroller.current;
    const row = focusKey ? container?.querySelector<HTMLElement>(`[data-key="${CSS.escape(focusKey)}"]`) : null;
    if (!container || !row) return;
    const offset = row.getBoundingClientRect().top - container.getBoundingClientRect().top + container.scrollTop;
    const top = offset - container.clientHeight / 3;
    container.scrollTo({ top: Math.max(top, 0) });
  }, [focusKey, shownType, shown.length]);

  /** A test match loads with every station empty; the operator types the teams in afterwards. */
  function loadTest() {
    void run(() => fieldCommand({ command: "load_match", match: { type: "test", number: 0, teams: [] } }));
  }

  async function load(entry: ScheduledMatch) {
    const replay = Boolean(entry.winner);
    if (replay && !await askConfirm(`確定要重賽 ${matchName(entry)}？`)) return;
    void run(() => apiSend("POST", "/api/v1/match/load", { key: entry.key, replay }));
  }

  return (
    <section className="card match-list-panel">
      <div className="match-list-top">
        {canRun && (
          <button className="secondary small" disabled={!canLoad || busy} onClick={loadTest}>
            載入測試賽
          </button>
        )}
        <span className="muted">
          {shownType === "playoff"
            ? `完成 ${finishedCount} / 最多 ${matches.filter((entry) => entry.type === "playoff").length}`
            : `完成 ${finishedCount} / ${shown.length}`}
        </span>
      </div>
      <nav className="tabs" aria-label="賽程類型">
        {matchTypeTabs.map(({ type, label }) => (
          <button
            key={type}
            className={shownType === type ? "tab current" : "tab"}
            aria-current={shownType === type ? "page" : undefined}
            onClick={() => setChosenType(type)}
          >
            {label}
          </button>
        ))}
      </nav>
      <div className="match-list-scroll" ref={scroller}>
        {shown.length === 0 ? (
          <p className="muted">尚無賽程</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>場次</th>
                <th>時間 / 比分</th>
                <th aria-label="操作" />
              </tr>
            </thead>
            <tbody>
              {shown.map((entry) => {
                const onField = entry.key === loadedKey;
                const undecided = entry.type === "playoff" && (!entry.redSeed || !entry.blueSeed);
                const rowClass = onField ? "on-field" : entry.winner ? winnerRowClasses[entry.winner] : "";
                return (
                  <tr key={entry.key} data-key={entry.key} className={rowClass}>
                    <td className="match-label">
                      {matchName(entry)}
                      <MatchTeams teams={entry.teams} sides={sides} />
                    </td>
                    <td className="match-detail">
                      {onField ? (
                        snapshot?.state === "running" ? "進行中" : (onFieldLabels[stage] ?? "已載入")
                      ) : entry.winner && entry.latest ? (
                        <span className="match-score" title={tiebreakText(entry.winner, entry.tiebreakReason) || undefined}>
                          <SideScores sides={sides} red={entry.latest.totals.red.score} blue={entry.latest.totals.blue.score} />
                          {entry.tiebreakReason && <small className="tiebreak-mark">同分・{winnerLabels[entry.winner]}</small>}
                        </span>
                      ) : entry.winner ? (
                        winnerLabels[entry.winner]
                      ) : (
                        formatTime(entry.scheduledTime)
                      )}
                    </td>
                    <td className="match-action">
                      {onField ? (
                        <span className="badge warn">場上</span>
                      ) : (
                        canLoad &&
                        !undecided && (
                          <button className="secondary small" disabled={busy} onClick={() => load(entry)}>
                            {entry.winner ? "重賽" : "載入"}
                          </button>
                        )
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </div>
      <div className="match-legend" aria-hidden>
        <span>
          <i className="won-red" />
          紅勝
        </span>
        <span>
          <i className="won-blue" />
          藍勝
        </span>
        <span>
          <i className="tied" />
          平手
        </span>
        <span>
          <i className="on-field" />
          進行中
        </span>
      </div>
      <ErrorText>{error}</ErrorText>
    </section>
  );
}

/** Each alliance's teams in small type, in the same left-to-right order as the field. */
function MatchTeams({ teams, sides }: { teams: number[]; sides: ("red" | "blue")[] }) {
  if (!teams.some(Boolean)) return null;
  const half = teams.length / 2;
  const byColor = { red: teams.slice(0, half), blue: teams.slice(half) };
  return (
    <span className="match-teams">
      {sides.map((color) => (
        <small key={color} className={`team-${color}`}>
          {byColor[color].map((team) => (team ? String(team) : "—")).join(" ")}
        </small>
      ))}
    </span>
  );
}

const winnerLabels: Record<string, string> = { red: "紅勝", blue: "藍勝", tie: "平手" };

/** What the match on the field is doing, by its result stage; it only plays once started. */
const onFieldLabels: Record<string, string> = { review: "待審核", committed: "待公布" };

function formatTime(scheduledTime?: number): string {
  if (!scheduledTime) return "";
  return new Date(scheduledTime * 1000).toLocaleTimeString("zh-TW", {
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  });
}

function firstUnfinishedType(matches: ScheduledMatch[]): string {
  for (const { type } of [...matchTypeTabs].reverse()) {
    if (matches.some((entry) => entry.type === type && !entry.hidden)) return type;
  }
  return "qualification";
}

/**
 * Reloads whenever results may have changed, so they appear as they post. Matches
 * can post faster than a listing loads, so only the latest request's answer is kept.
 */
function useScheduledMatches(withScores: boolean, resultsVersion: string): ReviewedMatch[] {
  const [matches, setMatches] = useState<ReviewedMatch[]>([]);
  const latestRequest = useRef(0);
  useEffect(() => {
    const request = ++latestRequest.current;
    const path = withScores ? "/api/v1/review/matches" : "/api/v1/matches";
    apiGet<{ matches: ReviewedMatch[] }>(path)
      .then((data) => {
        if (request === latestRequest.current) setMatches(data.matches);
      })
      .catch(() => undefined);
  }, [withScores, resultsVersion]);
  return matches;
}
