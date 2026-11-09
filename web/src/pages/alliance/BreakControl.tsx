import { useEffect, useState, type FormEvent } from "react";
import { apiSend } from "../../api";
import { useField } from "../../field";
import { Card, ErrorText, useAction } from "../../ui";

/** The manual's two standard breaks: before alliance selection and between rounds. */
const standardBreaks = [
  { seconds: 120, label: "2:00" },
  { seconds: 480, label: "8:00" },
];

const refreshPeriodMs = 250;
const millisecondsPerSecond = 1000;
const secondsPerMinute = 60;

function formatRemaining(totalSeconds: number): string {
  const minutes = Math.floor(totalSeconds / secondsPerMinute);
  const seconds = totalSeconds % secondsPerMinute;
  return `${minutes}:${String(seconds).padStart(2, "0")}`;
}

/** Starts and ends the countdown between matches. A match cannot start during one. */
export function BreakControl({ canRun }: { canRun: boolean }) {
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

  const start = (seconds: number) =>
    run(() => apiSend("POST", "/api/v1/break", { seconds, label, hideTimer }));

  function submit(event: FormEvent) {
    event.preventDefault();
    void start(Math.round(Number(minutes) * secondsPerMinute));
  }

  return (
    <Card title="休息倒數">
      {running ? (
        <div className="selection-clock">
          <span className="selection-time">
            {running.label}：{formatRemaining(Math.max(Math.ceil((running.endsAtMs - now) / millisecondsPerSecond), 0))}
          </span>
          {canRun && (
            <button className="secondary" disabled={busy} onClick={() => run(() => apiSend("DELETE", "/api/v1/break"))}>
              結束休息
            </button>
          )}
        </div>
      ) : canRun ? (
        <>
          <div className="actions">
            {standardBreaks.map(({ seconds, label: name }) => (
              <button key={seconds} className="secondary" disabled={busy} onClick={() => start(seconds)}>{name}</button>
            ))}
          </div>
          <form className="load-form" onSubmit={submit}>
            <label>
              分鐘
              <input type="number" min="0.1" step="0.5" value={minutes} onChange={(e) => setMinutes(e.target.value)} />
            </label>
            <label>
              畫面文字（英文）
              <input value={label} onChange={(e) => setLabel(e.target.value)} />
            </label>
            <label className="check">
              <input type="checkbox" checked={hideTimer} onChange={(e) => setHideTimer(e.target.checked)} />
              不切換觀眾畫面
            </label>
            <button className="secondary" disabled={busy}>開始休息</button>
          </form>
        </>
      ) : (
        <p className="muted">目前沒有休息倒數</p>
      )}
      <ErrorText>{error}</ErrorText>
    </Card>
  );
}
