import { connectedButBypassed, stopPathLost, type FieldSnapshot, type StationSnapshot } from "../../field";
import { stationOrder } from "../../sides";

export type AllianceColor = "red" | "blue";

/** What the team inputs hold before they are applied, per station name. */
export type LineupDraft = Record<string, string>;

interface AllianceStationsProps {
  snapshot: FieldSnapshot;
  /** Left first, as seen from the scoring table. */
  sides: AllianceColor[];
  teamsPerAlliance: number;
  lineup: LineupDraft;
  lineupEditable: boolean;
  /** Set when the lineup is fixed, such as a qualification match; shown on the boxes. */
  lineupLockedReason: string;
  onLineupChange: (station: string, team: string) => void;
  canBypass: boolean;
  canStop: boolean;
  busy: boolean;
  onBypass: (station: StationSnapshot) => void;
  onEStop: (station: StationSnapshot) => void;
}

const allianceNames: Record<AllianceColor, string> = { red: "紅方", blue: "藍方" };

/**
 * The two alliance boxes, laid out like Cheesy Arena's match play page: a team box
 * per station, then DS, radio, robot and bypass as solid colour cells.
 */
export function AllianceStations(props: AllianceStationsProps) {
  const { snapshot, sides, teamsPerAlliance } = props;
  const running = snapshot.state === "running";
  return (
    <div className="alliance-boxes">
      {sides.map((color, sideIndex) => {
        const prefix = color === "red" ? "R" : "B";
        const positions = [1, 2, 3].filter((position) => position <= teamsPerAlliance);
        const ordered = stationOrder(positions, sideIndex);
        return (
          <section key={color} className={`alliance-box ${color}`} aria-label={allianceNames[color]}>
            <div className="station-row heading">
              <span />
              <span>{allianceNames[color]}隊伍</span>
              <span>DS</span>
              <span>Radio</span>
              <span>機器人</span>
              <span>Bypass</span>
              {running && props.canStop && <span>急停</span>}
            </div>
            {ordered.map((position) => {
              const stationName = `${prefix}${position}`;
              const station = snapshot.stations.find((candidate) => candidate.station === stationName);
              if (!station) return null;
              return <StationRow key={stationName} {...props} station={station} position={position} />;
            })}
          </section>
        );
      })}
    </div>
  );
}

function StationRow({
  snapshot,
  station,
  position,
  lineup,
  lineupEditable,
  lineupLockedReason,
  onLineupChange,
  canBypass,
  canStop,
  busy,
  onBypass,
  onEStop,
}: AllianceStationsProps & { station: StationSnapshot; position: number }) {
  const running = snapshot.state === "running";
  const preMatch = snapshot.state === "pre_start";
  const empty = station.team === 0 && !lineupEditable;
  const noDriverStations = Boolean(snapshot.noDriverStations);
  const bypassClickable = canBypass && (preMatch || running) && station.team !== 0 && !busy;
  return (
    <div className={"station-row" + (empty ? " empty" : "")}>
      <span className="station-position">{position}</span>
      <input
        aria-label={`${station.station} 隊號`}
        className={"team-input" + (lineupLockedReason ? " locked" : "")}
        title={lineupLockedReason || undefined}
        inputMode="numeric"
        value={lineup[station.station] ?? (station.team ? String(station.team) : "")}
        readOnly={!lineupEditable}
        onChange={(event) => onLineupChange(station.station, event.target.value.replace(/\D/g, ""))}
      />
      {empty ? (
        <>
          <span className="status-cell idle" />
          <span className="status-cell idle" />
          <span className="status-cell idle" />
          <span className="status-cell idle" />
        </>
      ) : (
        <>
          <DriverStationCell station={station} noDriverStations={noDriverStations} />
          <LinkCell connected={station.link.radio} skip={noDriverStations} label="Radio" />
          <RobotCell station={station} noDriverStations={noDriverStations} stopLost={stopPathLost(snapshot, station)} />
          <button
            className={
              "status-cell bypass" +
              (station.bypass ? " on" : "") +
              (!noDriverStations && connectedButBypassed(station) ? " arrived" : "")
            }
            disabled={!bypassClickable}
            aria-pressed={station.bypass}
            title={
              !noDriverStations && connectedButBypassed(station)
                ? "已連線但仍 Bypass，這場不會啟用；按一下取消 Bypass"
                : station.bypass
                  ? "取消 Bypass"
                  : "Bypass 這個站位"
            }
            onClick={() => onBypass(station)}
          >
            {station.bypass ? "BYP" : ""}
          </button>
        </>
      )}
      {running && canStop && (
        <button
          className="status-cell estop-button"
          disabled={busy || station.team === 0 || station.eStop}
          title={`急停 ${station.station}`}
          onClick={() => onEStop(station)}
        >
          停
        </button>
      )}
    </div>
  );
}

function DriverStationCell({ station, noDriverStations }: { station: StationSnapshot; noDriverStations: boolean }) {
  if (noDriverStations) return <span className="status-cell idle">—</span>;
  if (station.link.wrongStation) {
    return (
      <span className="status-cell warn" title={`請移至 ${station.link.wrongStation}`}>
        →{station.link.wrongStation}
      </span>
    );
  }
  return (
    <span className={"status-cell " + (station.link.ds ? "ok" : "bad")} title="Driver Station 往返時間">
      {station.link.ds ? `${station.link.tripTimeMs}ms` : "✕"}
    </span>
  );
}

function LinkCell({ connected, skip, label }: { connected: boolean; skip: boolean; label: string }) {
  if (skip) return <span className="status-cell idle">—</span>;
  return (
    <span className={"status-cell " + (connected ? "ok" : "bad")} title={`${label}${connected ? "已連線" : "未連線"}`}>
      {connected ? "✓" : "✕"}
    </span>
  );
}

function RobotCell({
  station,
  noDriverStations,
  stopLost,
}: {
  station: StationSnapshot;
  noDriverStations: boolean;
  /** Why the robot is disabled while a stop path is away, if it is. */
  stopLost: string | null;
}) {
  if (station.eStop) return <span className="status-cell estop">E-STOP</span>;
  if (station.aStop) return <span className="status-cell estop">A-STOP</span>;
  if (stopLost) {
    return (
      <span className="status-cell estop" title={`${stopLost}，機器人已停用，恢復連線後自動啟用`}>
        停用
      </span>
    );
  }
  if (noDriverStations) return <span className="status-cell idle">—</span>;
  return (
    <span className={"status-cell " + (station.link.robot ? "ok" : "bad")} title="機器人電池電壓">
      {station.link.robot ? station.link.batteryVolts.toFixed(1) : "✕"}
    </span>
  );
}
