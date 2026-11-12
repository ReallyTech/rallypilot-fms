import { useCallback, useEffect, useState, type FormEvent } from "react";
import { apiGet, apiSend, fieldCommand, type User } from "../../api";
import { useField } from "../../field";
import { ErrorText, can, stationNames, useAction } from "../../ui";

interface ScheduledMatch {
  key: string;
  type: string;
  label: string;
  teams: number[];
  scheduledTime?: number;
  hidden?: boolean;
  winner?: string;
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
  const { match, snapshot } = useField();
  const stage = match?.stage ?? "none";
  const loadedKey = match?.match?.key;
  const canRun = can(user, "scorekeeper", "fta");
  const canSeeScores = can(user, "scorekeeper", "fta", "head_ref");
  const matches = useScheduledMatches(canSeeScores, stage);
  const loadedType = matches.find((entry) => entry.key === loadedKey)?.type;
  const [chosenType, setChosenType] = useState<string | null>(null);
  const shownType = chosenType ?? loadedType ?? firstUnfinishedType(matches);
  const [testFormOpen, setTestFormOpen] = useState(false);
  const { error, busy, run } = useAction();
  const canLoad = canRun && stage === "none";

  const shown = matches
    .filter((entry) => entry.type === shownType && !entry.hidden)
    .sort((first, second) => (first.number ?? 0) - (second.number ?? 0));
  const finishedCount = matches.filter((entry) => entry.type === shownType && entry.winner).length;

  function load(entry: ScheduledMatch) {
    const replay = Boolean(entry.winner);
    if (replay && !window.confirm(`確定要重賽 ${entry.label}？`)) return;
    void run(() => apiSend("POST", "/api/v1/match/load", { key: entry.key, replay }));
  }

  return (
    <section className="card match-list-panel">
      <div className="match-list-top">
        {canRun && (
          <button
            className="secondary small"
            disabled={!canLoad}
            aria-expanded={testFormOpen}
            onClick={() => setTestFormOpen(!testFormOpen)}
          >
            載入測試賽
          </button>
        )}
        <span className="muted">
          完成 {finishedCount} / {shown.length}
        </span>
      </div>
      {testFormOpen && canLoad && (
        <LoadTestForm
          busy={busy}
          onLoad={(test) =>
            void run(async () => {
              await fieldCommand({ command: "load_match", match: test });
              setTestFormOpen(false);
            })
          }
        />
      )}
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
      <div className="match-list-scroll">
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
                  <tr key={entry.key} className={rowClass}>
                    <td className="match-label">{entry.label}</td>
                    <td className="match-detail">
                      {onField ? (
                        snapshot?.state === "running" ? "進行中" : (onFieldLabels[stage] ?? "已載入")
                      ) : entry.winner && entry.latest ? (
                        <span className="match-score">
                          <span className="red-text">{entry.latest.totals.red.score}</span>
                          {" – "}
                          <span className="blue-text">{entry.latest.totals.blue.score}</span>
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

/** Reloads whenever the match on the field changes stage, so results appear as they post. */
function useScheduledMatches(withScores: boolean, stage: string): ReviewedMatch[] {
  const [matches, setMatches] = useState<ReviewedMatch[]>([]);
  const refresh = useCallback(() => {
    const path = withScores ? "/api/v1/review/matches" : "/api/v1/matches";
    apiGet<{ matches: ReviewedMatch[] }>(path)
      .then((data) => setMatches(data.matches))
      .catch(() => undefined);
  }, [withScores]);
  useEffect(refresh, [refresh, stage]);
  return matches;
}

function LoadTestForm({
  busy,
  onLoad,
}: {
  busy: boolean;
  onLoad: (match: { type: string; number: number; teams: number[] }) => void;
}) {
  const [number, setNumber] = useState("0");
  const [teams, setTeams] = useState<string[]>(["", "", "", "", "", ""]);

  function submit(event: FormEvent) {
    event.preventDefault();
    onLoad({ type: "test", number: Number(number) || 0, teams: teams.map((team) => Number(team) || 0) });
  }

  return (
    <form className="test-match-form" onSubmit={submit}>
      <label>
        編號
        <input type="number" min="0" value={number} onChange={(event) => setNumber(event.target.value)} />
      </label>
      {stationNames.map((station, index) => (
        <label key={station} className={station.startsWith("R") ? "red-text" : "blue-text"}>
          {station}
          <input
            inputMode="numeric"
            value={teams[index]}
            onChange={(event) =>
              setTeams(teams.map((team, position) => (position === index ? event.target.value : team)))
            }
          />
        </label>
      ))}
      <button className="secondary small" disabled={busy}>
        載入
      </button>
    </form>
  );
}
