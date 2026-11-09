import type { AllianceTotals } from "../../field";
import type { ScoreInputProps } from "..";

interface AllianceState {
  autoTower: string[];
  endgameTower: string[];
  fuelSensor: number[];
  fuelAdjust: number[];
}

const shifts = ["自動", "轉換", "Shift 1", "Shift 2", "Shift 3", "Shift 4", "終局"];
const towerLevels = ["None", "Level1", "Level2", "Level3"];

export function frc2026Summary(totals: AllianceTotals): string {
  return `燃料 ${totals.details?.numFuel ?? 0}・犯規得分 ${totals.foulPoints}・獎勵 RP ${totals.bonusRP}`;
}

export function Frc2026ScoreInputs({ alliance, score, teams, busy, send }: ScoreInputProps) {
  const state = (score.state as Record<string, AllianceState>)[alliance];
  return (
    <>
      <div className="fuel-grid">
        {shifts.map((name, shift) => (
          <div key={name} className="fuel">
            <span>{name}</span>
            <strong>{Math.max(state.fuelSensor[shift] + state.fuelAdjust[shift], 0)}</strong>
            <button className="secondary small" disabled={busy}
              onClick={() => send("adjust_fuel", { shift, delta: -1 })}>−</button>
            <button className="secondary small" disabled={busy}
              onClick={() => send("adjust_fuel", { shift, delta: 1 })}>＋</button>
          </div>
        ))}
      </div>
      {teams.map((team, robot) => team !== 0 && (
        <div key={robot} className="robot">
          <strong>{team}</strong>
          <label>
            自動塔
            <select value={state.autoTower[robot] || "None"} disabled={busy}
              onChange={(e) => send("set_tower", { endgame: false, robot, level: e.target.value })}>
              {towerLevels.map((level) => <option key={level}>{level}</option>)}
            </select>
          </label>
          <label>
            終局塔
            <select value={state.endgameTower[robot] || "None"} disabled={busy}
              onChange={(e) => send("set_tower", { endgame: true, robot, level: e.target.value })}>
              {towerLevels.map((level) => <option key={level}>{level}</option>)}
            </select>
          </label>
        </div>
      ))}
    </>
  );
}
