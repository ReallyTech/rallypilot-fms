import { useEffect, useRef, useState, type FormEvent } from "react";
import { apiGet, apiSend } from "../../api";
import { useField, type LiveScore } from "../../field";
import { seasonScreens } from "../../seasons";
import { useQueryParam, navigate } from "../../router";
import { SideScores, useAllianceSides } from "../../sides";
import { Card, ErrorText, useAction } from "../../ui";
import "./match.css";
import "./review.css";
import { matchName } from "../../matchName";

interface ScoreDocument {
  season: unknown;
  fouls: Record<string, { minor: number; major: number }>;
  cards: Record<string, string>;
  foulList: { id: number; alliance: string; major: boolean; team?: number; rule?: string }[] | null;
  redDisqualified: boolean;
  blueDisqualified: boolean;
}

interface Play {
  teams: number[];
  id: number;
  playNumber: number;
  status: string;
  committedAt?: number;
  postedAt?: number;
  score: ScoreDocument;
  totals: { red: { score: number }; blue: { score: number } };
}

interface ReviewMatch {
  key: string;
  type: string;
  label: string;
  number: number;
  teams: number[];
  hidden?: boolean;
  winner?: string;
  redSeed?: number;
  blueSeed?: number;
  playCount: number;
  latest?: Play;
}

interface Edit {
  at: number;
  actor: string;
  comment: string;
  before: Record<string, unknown>;
  after: Record<string, unknown>;
}

const matchTypes = [
  { type: "practice", label: "練習賽" },
  { type: "qualification", label: "資格賽" },
  { type: "playoff", label: "聯盟賽" },
];

const cardChoices = [
  { value: "", label: "無" },
  { value: "yellow", label: "黃牌" },
  { value: "red", label: "紅牌" },
  { value: "dq", label: "DQ" },
];

const allianceColumns = {
  red: { name: "red", label: "紅方", offset: 0 },
  blue: { name: "blue", label: "藍方", offset: 3 },
} as const;

/** The alliances left to right, as the field orientation puts them from the scoring table. */
function useAllianceColumns() {
  return useAllianceSides(false).sides.map((side) => allianceColumns[side]);
}

const millisecondsPerSecond = 1000;

const date = (seconds?: number) => (seconds ? new Date(seconds * millisecondsPerSecond).toLocaleString("zh-TW") : "尚未");

/** Where a match's latest result stands, in the words the crew uses. */
function resultStatus(play?: Play): { label: string; tone: string } {
  if (!play) return { label: "未賽", tone: "idle" };
  if (play.postedAt) return { label: "已公布", tone: "ok" };
  if (play.status === "committed") return { label: "待公布", tone: "warn" };
  return { label: "草稿", tone: "warn" };
}

/**
 * Match review: the match list on the left, the chosen match on the right with its
 * score, corrections, plays and edit history. Corrections always need a reason.
 */
export function MatchReviewPage() {
  const [key, setKey] = useQueryParam("key", "");
  const [matches, setMatches] = useState<ReviewMatch[]>([]);
  const { error, run } = useAction();
  // A result posted or replayed on the field shows here without a reload.
  const { resultsVersion } = useField();

  const refreshList = async () => {
    const listing = await apiGet<{ matches: ReviewMatch[] }>("/api/v1/review/matches");
    setMatches(listing.matches);
  };
  useEffect(() => {
    void run(refreshList);
  }, [run, resultsVersion]);

  const chosen = matches.find((match) => match.key === key);
  return (
    <div className="review-layout">
      <MatchList matches={matches} selected={key} onSelect={setKey} />
      <div className="review-detail">
        <ErrorText>{error}</ErrorText>
        {chosen ? (
          <MatchDetail key={chosen.key} match={chosen} onChanged={() => void run(refreshList)} />
        ) : (
          <Card title="比賽審查">
            <p className="muted">從左邊選一場比賽，查看成績、出賽紀錄與修改歷史。</p>
          </Card>
        )}
      </div>
    </div>
  );
}

function MatchList({
  matches,
  selected,
  onSelect,
}: {
  matches: ReviewMatch[];
  selected: string;
  onSelect: (key: string) => void;
}) {
  const selectedType = matches.find((match) => match.key === selected)?.type;
  const { sides } = useAllianceSides(false);
  const [shownType, setShownType] = useState(selectedType ?? "qualification");
  useEffect(() => {
    if (selectedType) setShownType(selectedType);
  }, [selectedType]);
  const shown = matches.filter((match) => match.type === shownType && !match.hidden);

  return (
    <section className="card review-list">
      <nav className="tabs" aria-label="比賽類型">
        {matchTypes.map(({ type, label }) => (
          <button
            key={type}
            className={shownType === type ? "tab current" : "tab"}
            aria-current={shownType === type ? "page" : undefined}
            onClick={() => setShownType(type)}
          >
            {label}
          </button>
        ))}
      </nav>
      {shown.length === 0 ? (
        <p className="muted">沒有場次</p>
      ) : (
        <ul className="review-matches">
          {shown.map((match) => {
            const status = resultStatus(match.latest);
            const totals = match.latest?.totals;
            return (
              <li key={match.key}>
                <button
                  className={"review-match" + (match.key === selected ? " selected" : "")}
                  aria-current={match.key === selected ? "true" : undefined}
                  aria-label={`${matchName(match)} ${totals ? `紅 ${totals.red.score} 比 藍 ${totals.blue.score} ` : ""}${status.label}`}
                  onClick={() => onSelect(match.key)}
                >
                  <span className="review-match-label">{matchName(match)}</span>
                  <span className={"review-match-score winner-" + (match.winner || "none")}>
                    {totals ? (
                      <>
                        <SideScores sides={sides} red={totals.red.score} blue={totals.blue.score} />
                      </>
                    ) : (
                      ""
                    )}
                  </span>
                  <span className={`badge ${status.tone}`}>{status.label}</span>
                </button>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}

function MatchDetail({ match, onChanged }: { match: ReviewMatch; onChanged: () => void }) {
  const [plays, setPlays] = useState<Play[]>([]);
  const [edits, setEdits] = useState<Edit[]>([]);
  const alliances = useAllianceColumns();
  const { error, run } = useAction();

  const refresh = async () => {
    if (match.playCount === 0) return;
    const [detail, history] = await Promise.all([
      apiGet<{ plays: Play[] }>(`/api/v1/review/matches/${encodeURIComponent(match.key)}`),
      apiGet<{ edits: Edit[] }>(`/api/v1/matches/${encodeURIComponent(match.key)}/edits`),
    ]);
    setPlays(detail.plays);
    setEdits(history.edits);
  };
  useEffect(() => {
    void run(refresh);
  }, [run]);

  // The official play is the last committed one; before that, the latest draft.
  const official = [...plays].reverse().find((play) => play.status === "committed") ?? plays.at(-1);
  const status = resultStatus(match.latest);
  const teams = official?.teams ?? match.teams;

  return (
    <>
      <Card title={matchName(match)}>
        <div className="review-summary">
          {alliances.map(({ name, label, offset }) => (
            <div key={name} className={`review-side ${name}` + (match.winner === name ? " won" : "")}>
              <span className="review-side-name">{label}</span>
              <span className="review-side-teams">
                {teams
                  .slice(offset, offset + 3)
                  .filter(Boolean)
                  .join("、") || "—"}
              </span>
              <span className="review-side-score">{official ? official.totals[name].score : "—"}</span>
            </div>
          ))}
        </div>
        <dl className="review-facts">
          <div>
            <dt>狀態</dt>
            <dd>
              <span className={`badge ${status.tone}`}>{status.label}</span>
              {match.winner === "tie" && " 平手"}
            </dd>
          </div>
          <div>
            <dt>出賽次數</dt>
            <dd>{match.playCount}</dd>
          </div>
          <div>
            <dt>提交</dt>
            <dd>{date(match.latest?.committedAt)}</dd>
          </div>
          <div>
            <dt>公布</dt>
            <dd>{date(match.latest?.postedAt)}</dd>
          </div>
        </dl>
        <div className="actions">
          <button className="secondary" onClick={() => navigate("/match/play?tab=schedule")}>
            到比賽控制重賽
          </button>
        </div>
        <ErrorText>{error}</ErrorText>
      </Card>

      {match.playCount === 0 ? (
        <Card>
          <p className="muted">這場比賽還沒有成績。</p>
        </Card>
      ) : (
        <>
          {official && (
            <CorrectionForm
              key={official.id}
              matchKey={match.key}
              playoff={match.type === "playoff"}
              play={official}
              onSaved={async () => {
                await refresh();
                onChanged();
              }}
            />
          )}
          <Card title="出賽紀錄">
            {plays.map((play) => (
              <details key={play.id}>
                <summary>
                  第 {play.playNumber} 次 · {resultStatus(play).label} ·{" "}
                  {alliances.map(({ name, label }) => `${label} ${play.totals[name].score}`).join(" : ")} · 提交 {date(play.committedAt)} · 公布 {date(play.postedAt)}
                </summary>
                <pre>{JSON.stringify(play.score, null, 2)}</pre>
              </details>
            ))}
          </Card>
          <Card title="修改歷史">
            {edits.length === 0 && <p className="muted">尚無修改</p>}
            {edits.map((edit, index) => (
              <article key={index} className="review-edit">
                <p>
                  <strong>{date(edit.at)}</strong> · {edit.actor} · {edit.comment}
                </p>
                <ul>
                  {Object.keys({ ...edit.before, ...edit.after })
                    .filter((name) => JSON.stringify(edit.before[name]) !== JSON.stringify(edit.after[name]))
                    .map((name) => (
                      <li key={name}>
                        {name}：{JSON.stringify(edit.before[name])} → {JSON.stringify(edit.after[name])}
                      </li>
                    ))}
                </ul>
              </article>
            ))}
          </Card>
        </>
      )}
    </>
  );
}

/** Corrects the official result with the same game inputs as live scoring, plus fouls and cards. */
function CorrectionForm({
  matchKey,
  playoff,
  play,
  onSaved,
}: {
  matchKey: string;
  playoff: boolean;
  play: Play;
  onSaved: () => Promise<void>;
}) {
  const alliances = useAllianceColumns();
  const [draft, setDraft] = useState<ScoreDocument>(() => ({
    ...play.score,
    // Every team gets a card choice; teams without a card are left out of the stored map.
    cards: {
      ...Object.fromEntries(play.teams.filter((team) => team !== 0).map((team) => [String(team), ""])),
      ...play.score.cards,
    },
  }));
  const [comment, setComment] = useState("");
  const [message, setMessage] = useState("");
  const { error, busy, run } = useAction();
  const scoreAction = useAction();
  // The server scores the draft by the game's rules, so the totals and inputs match live scoring.
  const [live, setLive] = useState<LiveScore | null>(null);
  const latestRequest = useRef(0);
  const screens = seasonScreens(live?.seasonId);
  const scorePath = `/api/v1/matches/${encodeURIComponent(matchKey)}/edit/score`;
  const stored = (doc: ScoreDocument) => ({
    ...doc,
    cards: Object.fromEntries(Object.entries(doc.cards).filter(([, card]) => card !== "")),
  });

  useEffect(() => {
    const request = ++latestRequest.current;
    apiSend<{ live: LiveScore }>("POST", scorePath, { score: stored(draft) })
      .then((answer) => {
        if (request === latestRequest.current) setLive(answer.live);
      })
      .catch(() => undefined);
  }, [draft, scorePath]);

  /** A playoff card belongs to the whole alliance and decides whether it loses the match. */
  function setCard(alliance: string, teams: number[], card: string) {
    const cards = { ...draft.cards, ...Object.fromEntries(teams.map((team) => [String(team), card])) };
    const disqualified = playoff && (card === "red" || card === "dq");
    setDraft({
      ...draft,
      cards,
      ...(alliance === "red" ? { redDisqualified: disqualified } : { blueDisqualified: disqualified }),
    });
  }

  function sendScore(alliance: string, command: string, args: Record<string, unknown>) {
    void scoreAction.run(async () => {
      const answer = await apiSend<{ score: ScoreDocument }>("POST", scorePath, {
        score: stored(draft),
        command,
        alliance,
        args,
      });
      setDraft((current) => ({ ...current, season: answer.score.season }));
    });
  }

  function submit(event: FormEvent) {
    event.preventDefault();
    setMessage("");
    void run(async () => {
      await apiSend("POST", `/api/v1/matches/${encodeURIComponent(matchKey)}/edit`, {
        score: stored(draft),
        comment,
      });
      setComment("");
      setMessage("已儲存更正");
      await onSaved();
    });
  }

  return (
    <Card title="更正官方成績">
      <form className="review-correction" onSubmit={submit}>
        <div className="review-alliances">
          {alliances.map(({ name, label, offset }) => {
            const fouls = draft.fouls[name] ?? { minor: 0, major: 0 };
            const allianceTeams = play.teams.slice(offset, offset + 3).filter(Boolean);
            return (
              <fieldset key={name} className={`review-alliance ${name}`}>
                <legend>
                  {label}
                  {live ? ` ${live[name].score} 分` : ""}
                </legend>
                {live && screens && (
                  <screens.ScoreInputs
                    alliance={name}
                    score={live}
                    teams={play.teams.slice(offset, offset + 3)}
                    busy={scoreAction.busy}
                    send={(command, args) => sendScore(name, command, args)}
                  />
                )}
                {(["minor", "major"] as const).map((kind) => (
                  <label key={kind} className="settings-field">
                    <span>{kind === "minor" ? "一般犯規" : "重大犯規"}</span>
                    <input
                      type="number"
                      min="0"
                      value={fouls[kind]}
                      onChange={(event) =>
                        setDraft({
                          ...draft,
                          fouls: { ...draft.fouls, [name]: { ...fouls, [kind]: Number(event.target.value) } },
                        })
                      }
                    />
                  </label>
                ))}
                {allianceTeams.map((team) => (
                  <label key={team} className="settings-field">
                    <span>{team} 牌</span>
                    <select
                      value={draft.cards[String(team)] ?? ""}
                      onChange={(event) =>
                        setCard(name, playoff ? allianceTeams : [team], event.target.value)
                      }
                    >
                      {cardChoices.map((choice) => (
                        <option key={choice.value} value={choice.value}>
                          {choice.label}
                        </option>
                      ))}
                    </select>
                  </label>
                ))}
              </fieldset>
            );
          })}
        </div>
        {(draft.foulList?.length ?? 0) > 0 && (
          <div>
            <h3>犯規紀錄</h3>
            <ul>
              {draft.foulList?.map((foul, index) => (
                <li key={foul.id || index}>
                  {foul.alliance === "red" ? "紅方" : "藍方"} · {foul.major ? "重大" : "一般"}
                  {foul.rule ? ` · ${foul.rule}` : ""}
                  {foul.team ? ` · ${foul.team}` : ""}
                </li>
              ))}
            </ul>
          </div>
        )}
        <label className="settings-field">
          <span>修改原因（必填）</span>
          <input required value={comment} onChange={(event) => setComment(event.target.value)} />
        </label>
        <div className="actions">
          <button disabled={busy || !comment.trim()}>儲存更正</button>
        </div>
        {message && (
          <p role="status" className="ok-text">
            {message}
          </p>
        )}
        <ErrorText>{scoreAction.error}</ErrorText>
        <ErrorText>{error}</ErrorText>
      </form>
    </Card>
  );
}
