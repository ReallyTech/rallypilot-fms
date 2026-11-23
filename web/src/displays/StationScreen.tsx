import { useEffect, useState } from "react";
import { useField } from "../field";
import { Logo } from "./parts";
import { useAudienceMode, useMatchLoad } from "./topics";

type StationMode = "match" | "break" | "logo" | "blank" | "field_reset" | "volunteers";

const tickMs = 250;

function clock(totalSeconds: number): string {
  const seconds = Math.max(totalSeconds, 0);
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

/** Seconds left on the break countdown, ticking on its own. */
function useBreakSeconds(endsAtMs?: number): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!endsAtMs) return undefined;
    const timer = window.setInterval(() => setNow(Date.now()), tickMs);
    return () => window.clearInterval(timer);
  }, [endsAtMs]);
  return endsAtMs ? Math.ceil((endsAtMs - now) / 1000) : 0;
}

/**
 * The screen at one driver station, as in Cheesy Arena: the team and its
 * connection during matches, the break countdown, the logo, or the field crew's
 * signals, as match control chooses.
 */
export function StationScreen({ station }: { station: string }) {
  const presentation = useAudienceMode();
  const loaded = useMatchLoad();
  const { snapshot } = useField();
  const breakSeconds = useBreakSeconds(presentation?.break?.endsAtMs);
  // As in Cheesy Arena, a field signal stays up until match control, the next
  // load or the match start changes it, even once the light itself goes out.
  const mode: StationMode = (presentation?.station as StationMode | undefined) ?? "match";
  const side = station.startsWith("R") ? "red" : "blue";

  switch (mode) {
    case "blank":
      return <div className="station-screen blank" />;
    case "logo":
      return (
        <div className="station-screen logo">
          <Logo />
        </div>
      );
    case "break":
      return (
        <div className="station-screen break">
          <p className="station-break-label">{presentation?.break?.label || "Break"}</p>
          <p className="station-break-clock">{clock(breakSeconds)}</p>
        </div>
      );
    case "field_reset":
      return (
        <div className="station-screen signal field-reset">
          <p>FIELD RESET</p>
          <small>Teams may collect their robots</small>
        </div>
      );
    case "volunteers":
      return (
        <div className="station-screen signal volunteers">
          <p>FIELD VOLUNTEERS</p>
          <small>Field staff, please enter the field</small>
        </div>
      );
  }

  const entry = loaded?.stations.find((candidate) => candidate.station === station);
  const team = entry?.team;
  const status = snapshot?.stations.find((candidate) => candidate.station === station);
  const match = loaded?.match;
  const seed = side === "red" ? match?.redSeed : match?.blueSeed;
  const detail =
    match?.type === "playoff" && seed ? `Alliance ${seed}` : match?.type === "qualification" && entry?.rank ? `Rank ${entry.rank}` : "";
  // The alliance colour means the Driver Station is not connected; blinking, the robot.
  // A match run without Driver Stations bypasses every station, which says nothing.
  let connection = "connected";
  if (snapshot?.noDriverStations) connection = "connected";
  else if (status?.bypass) connection = "bypass";
  else if (snapshot && status && team) {
    if (!status.link.ds) connection = "no-ds";
    else if (!status.link.robot) connection = "no-robot";
  }
  const running = snapshot?.state === "running";
  return (
    <div className={`station-screen match ${side} ${connection}`}>
      <span className="station-name">{station}</span>
      {team ? (
        <>
          <p className="station-team">{team.number}</p>
          <p className="station-team-name">{team.nickname || team.name}</p>
          {detail && <p className="station-detail">{detail}</p>}
        </>
      ) : (
        <p className="station-empty">No team</p>
      )}
      {connection === "bypass" && <span className="station-flag">BYPASS</span>}
      {running && <span className="station-clock">{clock(snapshot?.secondsRemaining ?? 0)}</span>}
    </div>
  );
}
