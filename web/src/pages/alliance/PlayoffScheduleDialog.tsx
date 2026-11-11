import { useEffect, useState, type FormEvent } from "react";
import { apiGet, apiSend } from "../../api";
import { ErrorText, useAction } from "../../ui";
import "./alliance.css";

interface PlannedMatch {
  key: string;
  label: string;
}

interface BreakDraft {
  beforeMatchKey: string;
  minutes: string;
  label: string;
}

interface PlanResponse {
  format: string;
  matches: PlannedMatch[];
  breaks: { beforeMatchKey: string; seconds: number; label: string }[];
}

const secondsPerMinute = 60;
const millisecondsPerMinute = 60_000;
/** Cheesy Arena spaces its playoff matches about this far apart. */
const defaultIntervalMinutes = "9";
/** M1 defaults to the next quarter hour, leaving time to set up. */
const startRoundingMinutes = 15;

const formatNames: Record<string, string> = {
  double_elimination: "雙敗",
  single_elimination: "單敗",
};

/** The value a datetime-local input takes, in this computer's time. */
function toLocalInput(date: Date): string {
  const shifted = new Date(date.getTime() - date.getTimezoneOffset() * millisecondsPerMinute);
  return shifted.toISOString().slice(0, 16);
}

function nextQuarterHour(): Date {
  const date = new Date();
  date.setSeconds(0, 0);
  date.setMinutes(Math.ceil((date.getMinutes() + 1) / startRoundingMinutes) * startRoundingMinutes);
  return date;
}

function clockTime(date: Date): string {
  return date.toLocaleTimeString("zh-TW", { hour: "2-digit", minute: "2-digit", hour12: false });
}

/**
 * Asks when M1 starts, how far apart matches are and which breaks to plan, then
 * builds the bracket and puts its matches into the schedule. The suggested breaks
 * follow Cheesy Arena: field breaks between the early rounds and an awards break
 * before each finals match.
 */
export function PlayoffScheduleDialog({ onClose, onBuilt }: { onClose: () => void; onBuilt: () => void }) {
  const [plan, setPlan] = useState<PlanResponse | null>(null);
  const [start, setStart] = useState(() => toLocalInput(nextQuarterHour()));
  const [intervalMinutes, setIntervalMinutes] = useState(defaultIntervalMinutes);
  const [breaks, setBreaks] = useState<BreakDraft[]>([]);
  const { error, busy, run } = useAction();

  useEffect(() => {
    void run(async () => {
      const loaded = await apiGet<PlanResponse>("/api/v1/playoffs/plan");
      setPlan(loaded);
      setBreaks(
        loaded.breaks.map((planned) => ({
          beforeMatchKey: planned.beforeMatchKey,
          minutes: String(planned.seconds / secondsPerMinute),
          label: planned.label,
        })),
      );
    });
  }, [run]);

  const matches = plan?.matches ?? [];
  const intervalMs = Number(intervalMinutes) * millisecondsPerMinute;
  // The same arithmetic as the server: each break pushes every later match back.
  const breakMs = new Map(breaks.map((draft) => [draft.beforeMatchKey, Number(draft.minutes) * millisecondsPerMinute]));
  const startMs = new Date(start).getTime();
  const lastStartMs = matches.reduce(
    (at, match, index) => at + (breakMs.get(match.key) ?? 0) + (index > 0 ? intervalMs : 0),
    startMs,
  );
  const preview = Number.isFinite(lastStartMs) && matches.length > 0 && intervalMs > 0;

  function updateBreak(index: number, change: Partial<BreakDraft>) {
    setBreaks(breaks.map((draft, position) => (position === index ? { ...draft, ...change } : draft)));
  }

  function addBreak() {
    const unused = matches.find((match) => !breaks.some((draft) => draft.beforeMatchKey === match.key));
    if (unused) setBreaks([...breaks, { beforeMatchKey: unused.key, minutes: "8", label: "Field Break" }]);
  }

  function submit(event: FormEvent) {
    event.preventDefault();
    void run(async () => {
      await apiSend("POST", "/api/v1/playoffs/generate", {
        startTime: new Date(start).toISOString(),
        intervalSeconds: Math.round(Number(intervalMinutes) * secondsPerMinute),
        breaks: breaks.map((draft) => ({
          beforeMatchKey: draft.beforeMatchKey,
          seconds: Math.round(Number(draft.minutes) * secondsPerMinute),
          label: draft.label,
        })),
      });
      onBuilt();
    });
  }

  return (
    <div className="modal-backdrop">
      <form className="card playoff-schedule-dialog" onSubmit={submit} aria-label="聯盟賽賽程">
        <h2>建立聯盟賽賽程</h2>
        {plan && (
          <p className="muted">
            {formatNames[plan.format] ?? plan.format}，共 {matches.length} 場（含必要時才進行的場次）。賽制在活動設定裡改。
          </p>
        )}
        <div className="playoff-schedule-times">
          <label className="settings-field">
            <span>M1 開始時間</span>
            <input type="datetime-local" required value={start} onChange={(event) => setStart(event.target.value)} />
          </label>
          <label className="settings-field">
            <span>每場間隔（分鐘）</span>
            <input
              type="number"
              min="1"
              step="0.5"
              required
              value={intervalMinutes}
              onChange={(event) => setIntervalMinutes(event.target.value)}
            />
          </label>
        </div>

        <h3>預定休息</h3>
        <p className="muted">前一場成績公布後自動開始倒數。畫面文字用英文，跟觀眾畫面一致。</p>
        {breaks.length > 0 && (
          <table className="playoff-breaks">
            <thead>
              <tr>
                <th>在哪一場之前</th>
                <th>分鐘</th>
                <th>畫面文字</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {breaks.map((draft, index) => (
                <tr key={index}>
                  <td>
                    <select
                      aria-label="在哪一場之前"
                      value={draft.beforeMatchKey}
                      onChange={(event) => updateBreak(index, { beforeMatchKey: event.target.value })}
                    >
                      {matches.map((match) => (
                        <option key={match.key} value={match.key}>
                          {match.label}
                        </option>
                      ))}
                    </select>
                  </td>
                  <td>
                    <input
                      aria-label="休息分鐘"
                      type="number"
                      min="1"
                      max="60"
                      step="0.5"
                      required
                      value={draft.minutes}
                      onChange={(event) => updateBreak(index, { minutes: event.target.value })}
                    />
                  </td>
                  <td>
                    <input
                      aria-label="畫面文字"
                      value={draft.label}
                      onChange={(event) => updateBreak(index, { label: event.target.value })}
                    />
                  </td>
                  <td>
                    <button
                      type="button"
                      className="secondary small"
                      onClick={() => setBreaks(breaks.filter((_, position) => position !== index))}
                    >
                      刪除
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        <button type="button" className="secondary small" disabled={matches.length === 0} onClick={addBreak}>
          新增休息
        </button>

        {preview && (
          <p>
            M1 {clockTime(new Date(startMs))}，最後一場約 {clockTime(new Date(lastStartMs))}
          </p>
        )}
        <ErrorText>{error}</ErrorText>
        <div className="actions">
          <button disabled={busy || !plan}>建立賽圖與賽程</button>
          <button type="button" className="secondary" disabled={busy} onClick={onClose}>
            稍後再設定
          </button>
        </div>
      </form>
    </div>
  );
}
