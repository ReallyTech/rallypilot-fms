import type { AllianceName } from "../field";
import { sideTeams } from "./data";
import { Logo } from "./parts";
import { TeamAvatar } from "./TeamAvatar";
import { stationNumbers, useMatchLoad, useMatchTime, useRealtimeScore } from "./topics";

const alwaysActivePhases = ["auto", "transition_shift", "endgame"];
const activeUnlessWonAuto = ["shift_1", "shift_3"];
const activeIfWonAuto = ["shift_2", "shift_4"];

export function hubActive(phase: string | undefined, wonAuto: boolean | undefined): boolean {
  if (!phase) {
    return false;
  }
  if (alwaysActivePhases.includes(phase)) {
    return true;
  }
  if (activeUnlessWonAuto.includes(phase)) {
    return !wonAuto;
  }
  return activeIfWonAuto.includes(phase) && Boolean(wonAuto);
}

/** The score bar over the video, and larger on the wall screen. */
export function MatchBar({ sides, large = false }: { sides: readonly AllianceName[]; large?: boolean }) {
  const clock = useMatchTime();
  const score = useRealtimeScore();
  const lineup = stationNumbers(useMatchLoad());
  const gameState = score?.state as Record<AllianceName, { wonAuto?: boolean }> | null | undefined;

  const side = (alliance: AllianceName) => (
    <div className={`score-side ${alliance}`} key={alliance}>
      <div className="score-teams">
        {sideTeams(lineup, alliance).map((team) => team !== 0 && (
          <span key={team}>
            <TeamAvatar team={team} />
            {team}
          </span>
        ))}
      </div>
      <strong className="score-value">{score?.[alliance].score ?? 0}</strong>
      {score?.seasonId === "frc2026" && (
        <p className="score-strip">
          FUEL {String(score[alliance].details?.numFuel ?? 0)} / {String(score[alliance].details?.fuelGoal ?? 0)}
          {" · "}HUB {hubActive(clock?.phase, gameState?.[alliance]?.wonAuto) ? "ACTIVE" : "INACTIVE"}
        </p>
      )}
    </div>
  );

  return (
    <div className={large ? "score-bar wall-bar" : "score-bar"}>
      {side(sides[0])}
      <div className="match-clock">
        <Logo square />
        <b>{clock?.secondsRemaining ?? 0}</b>
        <small>{clock?.phase?.replaceAll("_", " ")}</small>
      </div>
      {side(sides[1])}
    </div>
  );
}
