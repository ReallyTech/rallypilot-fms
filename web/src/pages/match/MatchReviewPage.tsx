import { useEffect, useState } from "react";
import { ApiError, apiGet, apiSend } from "../../api";
import { useQueryParam, navigate } from "../../router";
import { Card, ErrorText, useAction } from "../../ui";
import "./match.css";
interface ScoreDocument {
  season: unknown;
  fouls: Record<string, { minor: number; major: number }>;
  cards: Record<string, string>;
  ruleCalls: unknown[];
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
/** A stored play is a draft until committed; posting is shown by its own time column. */
const playStatusLabels: Record<string, string> = { draft: "草稿", committed: "已提交" };

interface ReviewMatch {
  key: string;
  label: string;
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
const date = (seconds?: number) => (seconds ? new Date(seconds * 1000).toLocaleString() : "尚未");
export function MatchReviewPage() {
  const [key, setKey] = useQueryParam("key", "");
  const [matches, setMatches] = useState<ReviewMatch[]>([]);
  const [plays, setPlays] = useState<Play[]>([]);
  const [edits, setEdits] = useState<Edit[]>([]);
  const [draft, setDraft] = useState<ScoreDocument | null>(null);
  const [season, setSeason] = useState("");
  const [comment, setComment] = useState("");
  const { error, busy, run } = useAction();
  const refresh = async () => {
    const listing = await apiGet<{ matches: ReviewMatch[] }>("/api/v1/review/matches");
    setMatches(listing.matches);
    if (key) {
      const detail = await apiGet<{ plays: Play[] }>(`/api/v1/review/matches/${encodeURIComponent(key)}`);
      setPlays(detail.plays);
      const official = [...detail.plays].reverse().find((play) => play.status === "committed") ?? detail.plays.at(-1);
      setDraft(
        official
          ? {
              ...official.score,
              cards: {
                ...Object.fromEntries(official.teams.filter((team) => team !== 0).map((team) => [String(team), ""])),
                ...official.score.cards,
              },
            }
          : null,
      );
      setSeason(JSON.stringify(official?.score.season, null, 2));
      const history = await apiGet<{ edits: Edit[] }>(`/api/v1/matches/${encodeURIComponent(key)}/edits`);
      setEdits(history.edits);
    }
  };
  useEffect(() => {
    setDraft(null);
    setPlays([]);
    setEdits([]);
    void run(refresh);
  }, [key, run]);
  return (
    <>
      <Card title="比賽審查">
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                {["比賽", "出賽次數", "狀態 / 比分", "提交時間", "公布時間"].map((label) => (
                  <th key={label}>{label}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {matches.map((match) => (
                <tr key={match.key}>
                  <td>
                    <button onClick={() => setKey(match.key)}>{match.label}</button>
                  </td>
                  <td>{match.playCount}</td>
                  <td>
                    {match.latest &&
                      `${playStatusLabels[match.latest.status] ?? match.latest.status} · ${match.latest.totals.red.score} : ${match.latest.totals.blue.score}`}
                  </td>
                  <td>{date(match.latest?.committedAt)}</td>
                  <td>{date(match.latest?.postedAt)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>
      {draft && (
        <Card title={`${key} 官方成績`}>
          <form
            onSubmit={(event) => {
              event.preventDefault();
              void run(async () => {
                let parsedSeason: unknown;
                try {
                  parsedSeason = JSON.parse(season);
                } catch {
                  throw new ApiError(422, "遊戲狀態不是有效的 JSON");
                }
                // A blank choice means no card, which is stored by leaving the team out.
                const cards = Object.fromEntries(Object.entries(draft.cards).filter(([, card]) => card !== ""));
                await apiSend("POST", `/api/v1/matches/${encodeURIComponent(key)}/edit`, {
                  score: { ...draft, cards, season: parsedSeason },
                  comment,
                });
                await refresh();
                setComment("");
              });
            }}
          >
            {Object.entries(draft.fouls).map(([alliance, fouls]) => (
              <fieldset key={alliance}>
                <legend>{alliance === "red" ? "紅方" : "藍方"}</legend>
                {(["minor", "major"] as const).map((kind) => (
                  <label key={kind}>
                    {kind === "minor" ? "一般犯規" : "重大犯規"}
                    <input
                      type="number"
                      min="0"
                      value={fouls[kind]}
                      onChange={(event) =>
                        setDraft({
                          ...draft,
                          fouls: { ...draft.fouls, [alliance]: { ...fouls, [kind]: Number(event.target.value) } },
                        })
                      }
                    />
                  </label>
                ))}
              </fieldset>
            ))}
            {Object.entries(draft.cards).map(([team, card]) => (
              <label key={team}>
                {team} 牌
                <select
                  value={card}
                  onChange={(event) =>
                    setDraft({ ...draft, cards: { ...draft.cards, [team]: event.target.value } })
                  }
                >
                  {["", "yellow", "red", "dq"].map((value) => (
                    <option key={value} value={value}>
                      {value || "無"}
                    </option>
                  ))}
                </select>
              </label>
            ))}
            <p>規則判罰：{JSON.stringify(draft.ruleCalls)}</p>
            <label>
              遊戲狀態 JSON
              <textarea className="match-json" value={season} onChange={(event) => setSeason(event.target.value)} />
            </label>
            <label>
              修改原因（必填）
              <input required value={comment} onChange={(event) => setComment(event.target.value)} />
            </label>
            <button disabled={busy || !comment.trim()}>儲存更正</button>
          </form>
          <button onClick={() => navigate("/match/play?tab=schedule")}>重賽</button>
        </Card>
      )}
      {key && (
        <Card title="出賽歷史">
          {plays.map((play) => (
            <details key={play.id}>
              <summary>
                第 {play.playNumber} 次 · {playStatusLabels[play.status] ?? play.status} · 紅 {play.totals.red.score} : 藍 {play.totals.blue.score} ·
                提交 {date(play.committedAt)} · 公布 {date(play.postedAt)}
              </summary>
              <pre>{JSON.stringify(play.score, null, 2)}</pre>
            </details>
          ))}
        </Card>
      )}
      {key && (
        <Card title="修改歷史">
          {edits.length === 0 && <p>尚無修改</p>}
          {edits.map((edit, index) => (
            <article key={index}>
              <p>
                {date(edit.at)} · {edit.actor} · {edit.comment}
              </p>
              {Object.keys({ ...edit.before, ...edit.after })
                .filter((name) => JSON.stringify(edit.before[name]) !== JSON.stringify(edit.after[name]))
                .map((name) => (
                  <p key={name}>
                    {name}：{JSON.stringify(edit.before[name])} → {JSON.stringify(edit.after[name])}
                  </p>
                ))}
            </article>
          ))}
        </Card>
      )}
      <ErrorText>{error}</ErrorText>
    </>
  );
}
