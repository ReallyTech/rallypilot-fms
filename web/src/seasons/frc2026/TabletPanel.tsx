import { useEffect, useState } from "react";
import type { RefereeSummaryProps, TabletPanelProps } from "..";
import { allianceLabels, clockText } from "../../pages/referee/common";
import { phaseLabel } from "../../phaseLabels";

interface AllianceState {
  autoTower: string[];
  endgameTower: string[];
  fuelSensor: number[];
  fuelAdjust: number[];
  wonAuto: boolean;
}

/** Fuel periods in server order; the index is the game's shift number. */
const shiftPhases = ["auto", "transition_shift", "shift_1", "shift_2", "shift_3", "shift_4", "endgame", "post_match"];
const autoShift = 0;

const levelLabels: Record<string, string> = { None: "無", Level1: "第 1 層", Level2: "第 2 層", Level3: "第 3 層" };
/** One tap moves to the next level. Auto only scores level 1. */
const autoCycle = ["None", "Level1"];
const endgameCycle = ["None", "Level1", "Level2", "Level3"];

function hubActive(shift: number, wonAuto: boolean): boolean {
  switch (shiftPhases[shift]) {
    case "shift_1":
    case "shift_3":
      return !wonAuto;
    case "shift_2":
    case "shift_4":
      return wonAuto;
  }
  return true;
}

function fuelIn(state: AllianceState, shift: number): number {
  return Math.max(0, state.fuelSensor[shift] + state.fuelAdjust[shift]);
}

/** Fuel that scores: auto, and teleop in the shifts this alliance's hub was active. */
function scoredFuel(state: AllianceState) {
  let teleop = 0;
  for (let shift = autoShift + 1; shift < shiftPhases.length; shift++) {
    if (hubActive(shift, state.wonAuto)) teleop += fuelIn(state, shift);
  }
  return { auto: fuelIn(state, autoShift), teleop };
}

/** One scorer's tablet: the tower on the left, the hub on the right. */
export function Frc2026TabletPanel({ alliance, score, teams, send, phase, phaseSecondsRemaining, stage }: TabletPanelProps) {
  const state = (score.state as Record<string, AllianceState>)[alliance];
  const fuel = scoredFuel(state);

  return (
    <div className="split-panel">
      <section className="tower-side">
        <h2>
          Tower <small>點一下切換</small>
        </h2>
        <div className="tower-head">
          <span />
          <span>自動</span>
          <span>終局</span>
        </div>
        {teams.map(
          (team, robot) =>
            team !== 0 && (
              <div className="tower-row" key={robot}>
                <div className="tower-team">{team}</div>
                <TowerButton
                  label={`${team} 自動`}
                  auto
                  cycle={autoCycle}
                  level={state.autoTower[robot] || "None"}
                  onSet={(level) => send("set_tower", { endgame: false, robot, level })}
                />
                <TowerButton
                  label={`${team} 終局`}
                  cycle={endgameCycle}
                  level={state.endgameTower[robot] || "None"}
                  onSet={(level) => send("set_tower", { endgame: true, robot, level })}
                />
              </div>
            ),
        )}
      </section>
      <section className="hub-side">
        <HubStatus alliance={alliance} state={state} phase={phase} seconds={phaseSecondsRemaining} stage={stage} />
        <FuelCounter label="自動燃料" count={fuel.auto} onTap={(delta) => send("count_fuel", { auto: true, delta })} />
        <FuelCounter label="手動燃料" count={fuel.teleop} onTap={(delta) => send("count_fuel", { auto: false, delta })} />
      </section>
    </div>
  );
}

function TowerButton({
  label,
  auto,
  cycle,
  level,
  onSet,
}: {
  label: string;
  auto?: boolean;
  cycle: string[];
  level: string;
  onSet: (level: string) => void;
}) {
  // Quick taps build on the last tap rather than on the server's slower answer.
  const [shown, setShown] = useState(level);
  useEffect(() => setShown(level), [level]);
  const next = cycle[(cycle.indexOf(shown) + 1) % cycle.length];
  return (
    <button
      type="button"
      className={`tower-button${auto ? " auto" : ""}${shown !== "None" ? " on" : ""}`}
      aria-label={`${label}：${levelLabels[shown]}，按一下改為${levelLabels[next]}`}
      onClick={() => {
        setShown(next);
        onSet(next);
      }}
    >
      {levelLabels[shown] ?? shown}
    </button>
  );
}

function HubStatus({
  alliance,
  state,
  phase,
  seconds,
  stage,
}: {
  alliance: TabletPanelProps["alliance"];
  state: AllianceState;
  phase?: string;
  seconds?: number;
  stage: TabletPanelProps["stage"];
}) {
  const shift = phase ? shiftPhases.indexOf(phase) : -1;
  if (!phase || phase === "pause" || shift < 0) {
    const title = phase === "pause" ? "暫停" : stage === "playing" ? "賽前" : "賽後";
    return (
      <div className="hub-status">
        <div>
          <b>{title}</b>
          <span>{phase === "pause" ? `${seconds ?? 0} 秒後開始手動` : "比賽未進行"}</span>
        </div>
        <strong>{stage === "playing" ? "HUB 未開放" : "HUB 已關閉"}</strong>
      </div>
    );
  }
  const active = hubActive(shift, state.wonAuto);
  const nextActive = shift + 1 < shiftPhases.length - 1 ? hubActive(shift + 1, state.wonAuto) : active;
  return (
    <div className={active ? "hub-status active" : "hub-status"}>
      <div>
        <b>{phaseLabel(phase)}</b>
        <span>
          還有 {clockText(seconds ?? 0)}
          {nextActive !== active && (nextActive ? "，之後啟用" : "，之後停用")}
        </span>
      </div>
      <strong>
        {allianceLabels[alliance]} HUB {active ? "啟用" : "未啟用"}
      </strong>
    </div>
  );
}

function FuelCounter({ label, count, onTap }: { label: string; count: number; onTap: (delta: number) => void }) {
  return (
    <div className="fuel-counter">
      <span>{label}</span>
      <button type="button" aria-label={`${label}減一`} onClick={() => onTap(-1)}>
        −1
      </button>
      <b>{count}</b>
      <button type="button" aria-label={`${label}加一`} onClick={() => onTap(1)}>
        +1
      </button>
    </div>
  );
}

const shortLevels: Record<string, string> = { None: "—", Level1: "L1", Level2: "L2", Level3: "L3" };

/** The head referee's reading of one alliance: each robot's tower and the scored fuel. */
export function Frc2026RefereeSummary({ alliance, score, teams }: RefereeSummaryProps) {
  const state = (score.state as Record<string, AllianceState>)[alliance];
  const fuel = scoredFuel(state);
  return (
    <table className={`referee-summary ${alliance}`}>
      <thead>
        <tr>
          <th>{score[alliance].score} 分</th>
          {teams.map((team, robot) => (
            <th key={robot}>{team || "—"}</th>
          ))}
        </tr>
      </thead>
      <tbody>
        <tr>
          <td>自動</td>
          {teams.map((_, robot) => (
            <td key={robot}>{shortLevels[state.autoTower[robot] || "None"]}</td>
          ))}
        </tr>
        <tr>
          <td>終局</td>
          {teams.map((_, robot) => (
            <td key={robot}>{shortLevels[state.endgameTower[robot] || "None"]}</td>
          ))}
        </tr>
        <tr>
          <td>燃料</td>
          <td colSpan={teams.length}>
            自動 {fuel.auto}・手動 {fuel.teleop}
          </td>
        </tr>
      </tbody>
    </table>
  );
}
