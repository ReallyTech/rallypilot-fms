import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from "react";
import { ApiError, apiGet, apiSend, type User } from "./api";
import type { MatchState } from "./field";

interface Match {
  key: string;
  type: string;
  label: string;
  teams: number[];
  hidden?: boolean;
  winner?: string;
  redSeed?: number;
  blueSeed?: number;
}

interface Ranking {
  rank: number;
  team: number;
  played: number;
  rankingPoints: number;
  rankingScore: number;
  wins: number;
  losses: number;
  ties: number;
}

const shifts = ["自動", "轉換", "Shift 1", "Shift 2", "Shift 3", "Shift 4", "終局"];
const towerLevels = ["None", "Level1", "Level2", "Level3"];
const stationNames = ["R1", "R2", "R3", "B1", "B2", "B3"];

function can(user: User | null, ...roles: string[]): boolean {
  return user !== null && (user.role === "admin" || roles.includes(user.role));
}

/** Reports a failed request where the user acted, keeping the message on screen. */
function useAction() {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const run = useCallback(async (action: () => Promise<unknown>) => {
    setBusy(true);
    setError("");
    try {
      await action();
    } catch (failure) {
      setError(failure instanceof ApiError ? failure.message : "無法連線到伺服器");
    } finally {
      setBusy(false);
    }
  }, []);
  return { error, busy, run };
}

export function EventPanel({ user, match }: { user: User | null; match?: MatchState }) {
  const stage = match?.stage ?? "none";
  return (
    <>
      {match && match.match && <ScorePanel user={user} state={match} />}
      <MatchList user={user} stage={stage} />
      <Rankings stage={stage} />
      {can(user, "scorekeeper") && <PlayoffSetup />}
      {can(user) && <Setup />}
    </>
  );
}

function ScorePanel({ user, state }: { user: User | null; state: MatchState }) {
  const { error, busy, run } = useAction();
  const canScore = can(user, "referee", "head_ref", "scorekeeper", "fta");
  const editable = canScore && (state.stage === "playing" || state.stage === "review" || state.stage === "finished");
  const send = (body: Record<string, unknown>) => run(() => apiSend("POST", "/api/v1/match/score", body));
  const live = state.score;

  const stageLabel: Record<string, string> = {
    playing: "比賽中或待開賽",
    review: "審核中",
    committed: "已提交，待公布",
    finished: "測試賽結束",
  };

  return (
    <section className="card">
      <h2>
        {state.match?.label}
        {state.playNumber && state.playNumber > 1 ? `（第 ${state.playNumber} 次）` : ""}
        <span className="badge">{stageLabel[state.stage] ?? state.stage}</span>
      </h2>
      <div className="alliances">
        {(["red", "blue"] as const).map((alliance, side) => {
          const score = live[alliance];
          const summary = alliance === "red" ? live.redSummary : live.blueSummary;
          const teams = (state.match?.teams ?? []).slice(side * 3, side * 3 + 3);
          return (
            <div key={alliance} className={`alliance ${alliance}`}>
              <div className="score">{summary.score}</div>
              <div className="muted">
                燃料 {summary.numFuel}・犯規得分 {summary.foulPoints}・獎勵 RP {summary.bonusRP}
                {summary.playoffDQ && "・判負"}
              </div>
              {editable && (
                <>
                  <div className="fuel-grid">
                    {shifts.map((name, shift) => (
                      <div key={name} className="fuel">
                        <span>{name}</span>
                        <strong>{Math.max(score.fuelSensor[shift] + score.fuelAdjust[shift], 0)}</strong>
                        <button className="secondary small" disabled={busy}
                          onClick={() => send({ command: "adjust_fuel", alliance, shift, delta: -1 })}>−</button>
                        <button className="secondary small" disabled={busy}
                          onClick={() => send({ command: "adjust_fuel", alliance, shift, delta: 1 })}>＋</button>
                      </div>
                    ))}
                  </div>
                  {teams.map((team, robot) => (
                    <div key={robot} className="robot">
                      <strong>{team || "—"}</strong>
                      <label>
                        自動塔
                        <select value={score.autoTower[robot] || "None"} disabled={busy}
                          onChange={(e) => send({ command: "set_tower", alliance, endgame: false, robot, level: e.target.value })}>
                          {towerLevels.map((level) => <option key={level}>{level}</option>)}
                        </select>
                      </label>
                      <label>
                        終局塔
                        <select value={score.endgameTower[robot] || "None"} disabled={busy}
                          onChange={(e) => send({ command: "set_tower", alliance, endgame: true, robot, level: e.target.value })}>
                          {towerLevels.map((level) => <option key={level}>{level}</option>)}
                        </select>
                      </label>
                      <label>
                        牌
                        <select value={live.cards[String(team)] ?? ""} disabled={busy || !team}
                          onChange={(e) => send({ command: "set_card", team, card: e.target.value })}>
                          <option value="">無</option>
                          <option value="yellow">黃牌</option>
                          <option value="red">紅牌</option>
                          <option value="dq">DQ</option>
                        </select>
                      </label>
                    </div>
                  ))}
                  <div className="actions">
                    <button className="secondary small" disabled={busy}
                      onClick={() => send({ command: "add_foul", alliance, foul: { major: false, team: 0, rule: "" } })}>＋ Minor 犯規</button>
                    <button className="secondary small" disabled={busy}
                      onClick={() => send({ command: "add_foul", alliance, foul: { major: true, team: 0, rule: "" } })}>＋ Major 犯規</button>
                    <button className="secondary small" disabled={busy}
                      onClick={() => send({ command: "add_foul", alliance, foul: { major: false, team: 0, rule: "G206" } })}>＋ G206</button>
                    {(score.fouls ?? []).map((foul, index) => (
                      <button key={index} className="secondary small" disabled={busy} title="移除"
                        onClick={() => send({ command: "remove_foul", alliance, index })}>
                        ✕ {foul.rule || (foul.major ? "Major" : "Minor")}
                      </button>
                    ))}
                  </div>
                </>
              )}
            </div>
          );
        })}
      </div>
      <ResultActions user={user} state={state} />
      {error && <p role="alert" className="error">{error}</p>}
    </section>
  );
}

function ResultActions({ user, state }: { user: User | null; state: MatchState }) {
  const { error, busy, run } = useAction();
  const [note, setNote] = useState("");
  const keeper = can(user, "scorekeeper");
  const confirmed = state.score.confirmed;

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
            <button disabled={busy} onClick={() => run(() => apiSend("POST", "/api/v1/match/confirm"))}>確認分數</button>
          )}
          {keeper && (
            <>
              <input aria-label="提交備註" placeholder="備註（選填）" value={note} onChange={(e) => setNote(e.target.value)} />
              <button disabled={busy || !confirmed} onClick={() => run(() => apiSend("POST", "/api/v1/match/commit", { note }))}>
                提交成績
              </button>
            </>
          )}
        </>
      )}
      {keeper && state.stage === "committed" && (
        <button disabled={busy} onClick={() => run(() => apiSend("POST", "/api/v1/match/post"))}>公布成績</button>
      )}
      {keeper && (
        <button className="secondary" disabled={busy}
          onClick={() => {
            if (window.confirm("確定要放棄這場成績？之後需要重賽。")) {
              void run(() => apiSend("POST", "/api/v1/match/discard"));
            }
          }}>
          放棄
        </button>
      )}
      {error && <p role="alert" className="error">{error}</p>}
    </div>
  );
}

function MatchList({ user, stage }: { user: User | null; stage: string }) {
  const [matches, setMatches] = useState<Match[]>([]);
  const { error, busy, run } = useAction();
  const canLoad = can(user, "scorekeeper", "fta") && stage === "none";

  const refresh = useCallback(() => {
    apiGet<{ matches: Match[] }>("/api/v1/matches").then((data) => setMatches(data.matches)).catch(() => undefined);
  }, []);
  useEffect(refresh, [refresh, stage]);

  const visible = matches.filter((match) => !match.hidden);
  return (
    <section className="card">
      <h2>賽程</h2>
      {visible.length === 0 ? (
        <p className="muted">尚無賽程</p>
      ) : (
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>比賽</th>
                {stationNames.map((station) => <th key={station}>{station}</th>)}
                <th>結果</th>
                <th aria-label="操作" />
              </tr>
            </thead>
            <tbody>
              {visible.map((match) => {
                const undecided = match.type === "playoff" && (!match.redSeed || !match.blueSeed);
                return (
                  <tr key={match.key}>
                    <td>{match.label}</td>
                    {match.teams.map((team, i) => (
                      <td key={i} className={i < 3 ? "red-text" : "blue-text"}>{team || "—"}</td>
                    ))}
                    <td>{match.winner === "tie" ? "平手" : match.winner === "red" ? "紅方" : match.winner === "blue" ? "藍方" : ""}</td>
                    <td>
                      {canLoad && !undecided && (
                        <button className="secondary small" disabled={busy}
                          onClick={() => {
                            const replay = Boolean(match.winner);
                            if (!replay || window.confirm(`確定要重賽 ${match.label}？`)) {
                              void run(() => apiSend("POST", "/api/v1/match/load", { key: match.key, replay }));
                            }
                          }}>
                          {match.winner ? "重賽" : "載入"}
                        </button>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      {error && <p role="alert" className="error">{error}</p>}
    </section>
  );
}

function Rankings({ stage }: { stage: string }) {
  const [rankings, setRankings] = useState<Ranking[]>([]);
  useEffect(() => {
    apiGet<{ rankings: Ranking[] }>("/api/v1/rankings").then((data) => setRankings(data.rankings)).catch(() => undefined);
  }, [stage]);
  if (rankings.length === 0) {
    return null;
  }
  return (
    <section className="card">
      <h2>排名</h2>
      <div className="table-wrap">
        <table>
          <thead>
            <tr><th>名次</th><th>隊伍</th><th>RS</th><th>RP</th><th>戰績</th><th>場次</th></tr>
          </thead>
          <tbody>
            {rankings.map((r) => (
              <tr key={r.team}>
                <td>{r.rank}</td>
                <td>{r.team}</td>
                <td>{r.rankingScore.toFixed(2)}</td>
                <td>{r.rankingPoints}</td>
                <td>{r.wins}-{r.losses}-{r.ties}</td>
                <td>{r.played}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}

function FormCard({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="card">
      <h2>{title}</h2>
      {children}
    </section>
  );
}

function PlayoffSetup() {
  const [text, setText] = useState("");
  const [format, setFormat] = useState("double_elimination");
  const { error, busy, run } = useAction();
  const [message, setMessage] = useState("");

  function submit(event: FormEvent) {
    event.preventDefault();
    const alliances = text
      .split("\n")
      .map((line) => line.split(/[,\s]+/).map(Number).filter(Boolean))
      .filter((picks) => picks.length > 0)
      .map((picks, i) => ({ seed: i + 1, picks }));
    void run(async () => {
      await apiSend("PUT", "/api/v1/alliances", { alliances });
      await apiSend("POST", "/api/v1/playoffs/generate", { format });
      setMessage(`已產生 ${alliances.length} 聯盟賽圖`);
    });
  }

  return (
    <FormCard title="聯盟與季後賽">
      <form className="stack" onSubmit={submit}>
        <label>
          每行一個聯盟，依種子排序，隊長在最前面
          <textarea rows={4} value={text} placeholder={"254 1678 1114\n971 118 2056"} onChange={(e) => setText(e.target.value)} />
        </label>
        <label>
          賽制
          <select value={format} onChange={(e) => setFormat(e.target.value)}>
            <option value="double_elimination">雙敗</option>
            <option value="single_elimination">單敗</option>
          </select>
        </label>
        <button className="secondary" disabled={busy}>儲存並產生賽圖</button>
      </form>
      {message && <p className="muted">{message}</p>}
      {error && <p role="alert" className="error">{error}</p>}
    </FormCard>
  );
}

function Setup() {
  const [teams, setTeams] = useState("");
  const [matchType, setMatchType] = useState("qualification");
  const [perTeam, setPerTeam] = useState("10");
  const { error, busy, run } = useAction();
  const [message, setMessage] = useState("");

  function saveTeams(event: FormEvent) {
    event.preventDefault();
    const parsed = teams
      .split("\n")
      .map((line) => line.trim())
      .filter(Boolean)
      .map((line) => {
        const [number, ...name] = line.split(/[,\s]+/);
        return { number: Number(number), name: name.join(" ") };
      });
    void run(async () => {
      await apiSend("POST", "/api/v1/teams", { teams: parsed });
      setMessage(`已儲存 ${parsed.length} 隊`);
    });
  }

  function generate(event: FormEvent) {
    event.preventDefault();
    void run(async () => {
      const result = await apiSend<{ matches: unknown[] }>("POST", "/api/v1/schedule/generate", {
        type: matchType,
        matchesPerTeam: Number(perTeam),
        seed: Date.now(),
      });
      setMessage(`已產生 ${result.matches.length} 場，重新整理賽程後顯示`);
    });
  }

  return (
    <FormCard title="活動設定">
      <form className="stack" onSubmit={saveTeams}>
        <label>
          隊伍，每行一隊：隊號 隊名
          <textarea rows={4} value={teams} placeholder={"254 The Cheesy Poofs\n1678 Citrus Circuits"} onChange={(e) => setTeams(e.target.value)} />
        </label>
        <button className="secondary" disabled={busy}>儲存隊伍</button>
      </form>
      <form className="load-form" onSubmit={generate}>
        <label>
          賽程類型
          <select value={matchType} onChange={(e) => setMatchType(e.target.value)}>
            <option value="practice">練習</option>
            <option value="qualification">資格</option>
          </select>
        </label>
        <label>
          每隊場次
          <input type="number" min="1" value={perTeam} onChange={(e) => setPerTeam(e.target.value)} />
        </label>
        <button className="secondary" disabled={busy}>產生賽程</button>
      </form>
      {message && <p className="muted">{message}</p>}
      {error && <p role="alert" className="error">{error}</p>}
    </FormCard>
  );
}
