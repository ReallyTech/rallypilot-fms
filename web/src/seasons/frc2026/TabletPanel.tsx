import type { TabletPanelProps } from "..";

interface AllianceState {
  autoTower: string[];
  endgameTower: string[];
  fuelSensor: number[];
  fuelAdjust: number[];
  wonAuto: boolean;
}

/** Fuel periods in server order; each index is the game's shift number. */
const fuelPeriods = [
  { phase: "auto", label: "自動" },
  { phase: "transition_shift", label: "轉換" },
  { phase: "shift_1", label: "Shift 1" },
  { phase: "shift_2", label: "Shift 2" },
  { phase: "shift_3", label: "Shift 3" },
  { phase: "shift_4", label: "Shift 4" },
  { phase: "endgame", label: "終局" },
  { phase: "post_match", label: "賽後寬限" },
];

const shift1Index = 2;
const shift2Index = 3;
const shift3Index = 4;
const shift4Index = 5;

const towerChoices = [
  { level: "None", label: "無" },
  { level: "Level1", label: "第 1 層" },
  { level: "Level2", label: "第 2 層" },
  { level: "Level3", label: "第 3 層" },
];

/** The manual only awards level 1 in auto, so higher choices would mislead. */
const autoTowerChoices = towerChoices.slice(0, 2);

function hubActive(shift: number, wonAuto: boolean): boolean {
  if (shift === shift1Index || shift === shift3Index) {
    return !wonAuto;
  }
  if (shift === shift2Index || shift === shift4Index) {
    return wonAuto;
  }
  return true;
}

export function Frc2026TabletPanel({ alliance, score, teams, send, phase }: TabletPanelProps) {
  const state = (score.state as Record<string, AllianceState>)[alliance];
  const fuel = Number(score[alliance].details?.numFuel ?? 0);
  const goal = Number(score[alliance].details?.fuelGoal ?? 0);

  return (
    <>
      <section className="tablet-section">
        <h2>燃料 {fuel} / {goal}</h2>
        {goal > 0 && <progress aria-label="燃料目標" value={fuel} max={goal} />}
        <div className="tablet-grid">
          {fuelPeriods.map(({ phase: periodPhase, label }, shift) => {
            const current = phase === periodPhase;
            return (
              <section key={periodPhase} className={current ? "tablet-section current-shift" : "tablet-section"}
                aria-current={current ? "step" : undefined}>
                <h3>{label}{current && "・目前"}</h3>
                <span>{hubActive(shift, state.wonAuto) ? "Hub 啟用" : "Hub 未啟用"}</span>
                <strong>{Math.max(0, state.fuelSensor[shift] + state.fuelAdjust[shift])}</strong>
                <div className="tablet-buttons">
                  <button className="secondary" aria-label={`${label}燃料減一`}
                    onClick={() => send("adjust_fuel", { shift, delta: -1 })}>−</button>
                  <button className="secondary" aria-label={`${label}燃料加一`}
                    onClick={() => send("adjust_fuel", { shift, delta: 1 })}>＋</button>
                </div>
              </section>
            );
          })}
        </div>
      </section>
      {teams.map((team, robot) => team !== 0 && (
        <section className="tablet-section" key={robot}>
          <h2>隊伍 {team}・Tower</h2>
          <TowerChoice title="自動（只有第 1 層計分）" choices={autoTowerChoices} selected={state.autoTower[robot]}
            onSelect={(level) => send("set_tower", { endgame: false, robot, level })} />
          <TowerChoice title="終局" choices={towerChoices} selected={state.endgameTower[robot]}
            onSelect={(level) => send("set_tower", { endgame: true, robot, level })} />
        </section>
      ))}
    </>
  );
}

function TowerChoice({ title, choices, selected, onSelect }: {
  title: string;
  choices: typeof towerChoices;
  selected: string;
  onSelect: (level: string) => void;
}) {
  return (
    <div>
      <h3>{title}</h3>
      <div className="tablet-buttons">
        {choices.map(({ level, label }) => (
          <button key={level} className="secondary" aria-pressed={(selected || "None") === level} onClick={() => onSelect(level)}>
            {label}
          </button>
        ))}
      </div>
    </div>
  );
}
