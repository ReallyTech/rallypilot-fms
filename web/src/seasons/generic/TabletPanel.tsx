import { useEffect, useRef, useState, type FormEvent } from "react";
import type { TabletPanelProps } from "..";

const stepSizes = [-5, -1, 1, 5];

export function GenericTabletPanel({ alliance, score, send }: TabletPanelProps) {
  const entered = (score.state as Record<string, number>)[alliance];
  // Rapid taps build on the last value tapped, not on what the server has answered so far.
  const latestTotal = useRef(entered);
  const unacknowledgedTotals = useRef<number[]>([]);
  const [draft, setDraft] = useState(String(entered));

  useEffect(() => {
    const acknowledged = unacknowledgedTotals.current.lastIndexOf(entered);
    if (acknowledged >= 0) {
      unacknowledgedTotals.current.splice(0, acknowledged + 1);
    }
    if (unacknowledgedTotals.current.length === 0) {
      latestTotal.current = entered;
      setDraft(String(entered));
    }
  }, [entered]);

  function update(total: number) {
    latestTotal.current = Math.max(0, total);
    unacknowledgedTotals.current.push(latestTotal.current);
    setDraft(String(latestTotal.current));
    send("set_total", { total: latestTotal.current });
  }

  function submit(event: FormEvent) {
    event.preventDefault();
    const total = Number(draft);
    if (Number.isSafeInteger(total) && total >= 0) {
      update(total);
    }
  }

  return (
    <section className="tablet-section">
      <h2>總分</h2>
      <strong className="tablet-total">{entered}</strong>
      <div className="tablet-buttons">
        {stepSizes.map((step) => (
          <button key={step} className="secondary" onClick={() => update(latestTotal.current + step)}>
            {step > 0 ? "+" : "−"}{Math.abs(step)}
          </button>
        ))}
      </div>
      <form onSubmit={submit}>
        <label>
          直接輸入總分
          <input type="number" min="0" step="1" required inputMode="numeric" value={draft}
            onChange={(event) => setDraft(event.target.value)} />
        </label>
        <button>設定總分</button>
      </form>
    </section>
  );
}
