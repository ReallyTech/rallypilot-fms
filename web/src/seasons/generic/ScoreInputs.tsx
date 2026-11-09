import { useEffect, useState, type FormEvent } from "react";
import type { AllianceTotals } from "../../field";
import type { ScoreInputProps } from "..";

export function genericSummary(totals: AllianceTotals): string {
  return `總分 ${totals.matchPoints}・犯規得分 ${totals.foulPoints}`;
}

export function GenericScoreInputs({ alliance, score, busy, send }: ScoreInputProps) {
  const entered = (score.state as Record<string, number>)[alliance];
  const [total, setTotal] = useState(String(entered));

  // Another operator may enter the total, so the box follows the server.
  useEffect(() => setTotal(String(entered)), [entered]);

  function submit(event: FormEvent) {
    event.preventDefault();
    send("set_total", { total: Number(total) || 0 });
  }

  return (
    <form className="load-form" onSubmit={submit}>
      <label>
        總分
        <input type="number" min="0" inputMode="numeric" value={total} onChange={(e) => setTotal(e.target.value)} />
      </label>
      <button className="secondary" disabled={busy}>更新</button>
    </form>
  );
}
