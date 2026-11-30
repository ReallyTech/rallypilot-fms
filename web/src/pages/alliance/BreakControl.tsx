import { useEffect, useState, type FormEvent } from "react";
import { apiSend } from "../../api";
import { useField } from "../../field";
import { Card, ErrorText, useAction } from "../../ui";

/** The manual's two standard breaks: before alliance selection and between rounds. */
const standardBreaks = [
  { seconds: 120, label: "2:00" },
  { seconds: 480, label: "8:00" },
];

/** What the extend buttons add to a running countdown. */
const extensions = [
  { seconds: 60, label: "+1 分" },
  { seconds: 300, label: "+5 分" },
];

const refreshPeriodMs = 250;
const millisecondsPerSecond = 1000;
const secondsPerMinute = 60;

function formatRemaining(totalSeconds: number): string {
  const minutes = Math.floor(totalSeconds / secondsPerMinute);
  const seconds = totalSeconds % secondsPerMinute;
  return `${minutes}:${String(seconds).padStart(2, "0")}`;
}

/**
 * Starts, extends and ends the countdown between matches. A match cannot start
 * during one. Planned breaks start on their own when the match before them posts;
 * this is for the ones nobody planned. Compact is the narrow version beside
 * alliance selection.
 */
export function BreakControl({ canRun, compact = false }: { canRun: boolean; compact?: boolean }) {
  const { presentation } = useField();
  const { error, busy, run } = useAction();
  const [minutes, setMinutes] = useState("6");
  const [label, setLabel] = useState("Break");
  const [hideTimer, setHideTimer] = useState(false);
  const [now, setNow] = useState(() => Date.now());
  const running = presentation?.break;

  useEffect(() => {
    if (!running) {
      return undefined;
    }
    const timer = window.setInterval(() => setNow(Date.now()), refreshPeriodMs);
    return () => window.clearInterval(timer);
  }, [running]);

  const start = (seconds: number) => run(() => apiSend("POST", "/api/v1/break", { seconds, label, hideTimer }));

  function submit(event: FormEvent) {
    event.preventDefault();
    void start(Math.round(Number(minutes) * secondsPerMinute));
  }

  return (
    <Card title="休息倒數">
      <div className={compact ? "break-control compact" : "break-control"}>
        {running ? (
          <>
            <div className="break-running">
              <span className="break-label">{running.label}</span>
              <span className="selection-time">
                {formatRemaining(Math.max(Math.ceil((running.endsAtMs - now) / millisecondsPerSecond), 0))}
              </span>
            </div>
            {canRun && (
              <div className="actions">
                {extensions.map(({ seconds, label: name }) => (
                  <button
                    key={seconds}
                    className="secondary small"
                    disabled={busy}
                    onClick={() => run(() => apiSend("POST", "/api/v1/break/extend", { seconds }))}
                  >
                    {name}
                  </button>
                ))}
                <button
                  className="secondary small"
                  disabled={busy}
                  onClick={() => run(() => apiSend("DELETE", "/api/v1/break"))}
                >
                  結束休息
                </button>
              </div>
            )}
          </>
        ) : canRun ? (
          <>
            <div className="actions">
              {standardBreaks.map(({ seconds, label: name }) => (
                <button key={seconds} className="secondary" disabled={busy} onClick={() => start(seconds)}>
                  {name}
                </button>
              ))}
            </div>
            <form className={compact ? "stack" : "load-form"} onSubmit={submit}>
              <label>
                分鐘
                <input type="number" min="1" max="60" step="1" required value={minutes} onChange={(e) => setMinutes(e.target.value)} />
              </label>
              <label>
                畫面文字（英文）
                <input value={label} onChange={(e) => setLabel(e.target.value)} />
              </label>
              <label className="check">
                <input type="checkbox" checked={hideTimer} onChange={(e) => setHideTimer(e.target.checked)} />
                不切換觀眾畫面
              </label>
              <button className="secondary" disabled={busy}>
                開始休息
              </button>
            </form>
          </>
        ) : (
          <p className="muted">目前沒有休息倒數</p>
        )}
      </div>
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}
