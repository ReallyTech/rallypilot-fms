import { useCallback, useEffect, useState, type FormEvent } from "react";
import { apiGet, apiSend } from "../../api";
import { useField } from "../../field";
import { Card, ErrorText, useAction } from "../../ui";

interface PlannedBreak {
  id: number;
  matchType: string;
  beforeMatchKey: string;
  seconds: number;
  label: string;
  startedAt?: number;
}

interface ListedMatch {
  key: string;
  type: string;
  label: string;
  number?: number;
}

const secondsPerMinute = 60;

const typeOrder: Record<string, number> = { practice: 0, qualification: 1, playoff: 2 };

/**
 * The breaks planned between matches. Each one counts down on its own once the
 * match before it posts its result. Gaps between qualification time blocks and the
 * playoff breaks set when the bracket was built show up here too.
 */
export function PlannedBreaks({ canEdit }: { canEdit: boolean }) {
  const [breaks, setBreaks] = useState<PlannedBreak[]>([]);
  const [matches, setMatches] = useState<ListedMatch[]>([]);
  const { error, busy, run } = useAction();
  // A planned break is marked started when its countdown begins.
  const { presentation, resultsVersion } = useField();
  const breakRunning = Boolean(presentation?.break);

  const refresh = useCallback(async () => {
    const [planned, listed] = await Promise.all([
      apiGet<{ breaks: PlannedBreak[] }>("/api/v1/planned-breaks"),
      apiGet<{ matches: ListedMatch[] }>("/api/v1/matches"),
    ]);
    setBreaks(planned.breaks);
    setMatches(
      [...listed.matches].sort(
        (first, second) =>
          (typeOrder[first.type] ?? 9) - (typeOrder[second.type] ?? 9) || (first.number ?? 0) - (second.number ?? 0),
      ),
    );
  }, []);
  // Playoff matches appear in the list as results post.
  useEffect(() => {
    void run(refresh);
  }, [run, refresh, breakRunning, resultsVersion]);

  const labelOf = new Map(matches.map((match) => [match.key, match.label]));
  // The match each break follows, which is how people talk about them.
  const previousOf = new Map<string, string>();
  matches.forEach((match, index) => {
    const previous = matches[index - 1];
    if (previous && previous.type === match.type) previousOf.set(match.key, previous.label);
  });

  return (
    <Card title="預定休息">
      <p className="muted">前一場成績公布、下一場載入時自動開始倒數，每個休息只會開始一次。</p>
      {breaks.length === 0 ? (
        <p className="muted">還沒有預定休息。</p>
      ) : (
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>時間點</th>
                <th>長度</th>
                <th>畫面文字</th>
                <th>狀態</th>
                {canEdit && <th />}
              </tr>
            </thead>
            <tbody>
              {breaks.map((planned) => {
                const next = labelOf.get(planned.beforeMatchKey) ?? planned.beforeMatchKey;
                const previous = previousOf.get(planned.beforeMatchKey);
                return (
                  <tr key={planned.id}>
                    <td>{previous ? `${previous} 之後、${next} 之前` : `${next} 之前`}</td>
                    <td>{formatMinutes(planned.seconds)}</td>
                    <td>{planned.label}</td>
                    <td>{planned.startedAt ? <span className="muted">已開始</span> : "等待中"}</td>
                    {canEdit && (
                      <td>
                        <button
                          className="secondary small"
                          disabled={busy}
                          onClick={() =>
                            void run(async () => {
                              await apiSend("DELETE", `/api/v1/planned-breaks/${planned.id}`);
                              await refresh();
                            })
                          }
                        >
                          刪除
                        </button>
                      </td>
                    )}
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      {canEdit && <AddPlannedBreak matches={matches} onAdded={() => void run(refresh)} />}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}

function formatMinutes(seconds: number): string {
  const minutes = seconds / secondsPerMinute;
  return `${Number.isInteger(minutes) ? minutes : minutes.toFixed(1)} 分鐘`;
}

function AddPlannedBreak({ matches, onAdded }: { matches: ListedMatch[]; onAdded: () => void }) {
  // Each choice is "after match N"; the break is stored before the match that follows it.
  const choices = matches.flatMap((match, index) => {
    const next = matches[index + 1];
    return next && next.type === match.type ? [{ after: match, before: next }] : [];
  });
  const [beforeKey, setBeforeKey] = useState("");
  const [minutes, setMinutes] = useState("10");
  const [label, setLabel] = useState("Break");
  const { error, busy, run } = useAction();
  const chosen = beforeKey || choices[0]?.before.key || "";

  function submit(event: FormEvent) {
    event.preventDefault();
    void run(async () => {
      await apiSend("POST", "/api/v1/planned-breaks", {
        beforeMatchKey: chosen,
        seconds: Math.round(Number(minutes) * secondsPerMinute),
        label,
      });
      onAdded();
    });
  }

  if (choices.length === 0) {
    return <p className="muted">產生賽程後才能預定休息。</p>;
  }
  return (
    <form className="load-form" onSubmit={submit}>
      <label>
        在哪一場之後
        <select value={chosen} onChange={(event) => setBeforeKey(event.target.value)}>
          {choices.map(({ after, before }) => (
            <option key={before.key} value={before.key}>
              {after.label}
            </option>
          ))}
        </select>
      </label>
      <label>
        分鐘
        <input type="number" min="1" max="60" step="0.5" value={minutes} onChange={(e) => setMinutes(e.target.value)} />
      </label>
      <label>
        畫面文字（英文）
        <input value={label} onChange={(e) => setLabel(e.target.value)} />
      </label>
      <button className="secondary" disabled={busy || !chosen}>
        新增休息
      </button>
      <ErrorText>{error}</ErrorText>
    </form>
  );
}
