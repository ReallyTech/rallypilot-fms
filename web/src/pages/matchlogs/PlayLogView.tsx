import { useEffect, useMemo, useState } from "react";
import { getMatchLog, telemetryCsvUrl, type MatchLog, type StationTrack } from "../../api";
import { Link } from "../../router";
import { Card, ErrorText, stationNames } from "../../ui";
import {
  dsReportMismatches,
  formatMatchTime,
  formatStartedAt,
  hasFlag,
  missedPerSample,
  nearestSample,
  spansWhere,
  type MatchLogFlag,
} from "./samples";
import { Swatch, Timeline, type BandRow, type BandTone, type LineRow } from "./Timeline";

const batteryScaleVolts = 14;
const minimumTripScaleMs = 20;
const minimumMissedScale = 5;
const minimumScoreScale = 10;
const redStationCount = 3;

/** One play's recorded field data: the score, then each station's links and states. */
export function PlayLogView({ matchKey, play }: { matchKey: string; play: number }) {
  const [log, setLog] = useState<MatchLog | null>(null);
  const [error, setError] = useState("");
  // One cursor for the whole page, so every station shows the same moment.
  const [cursorMs, setCursorMs] = useState<number | null>(null);

  useEffect(() => {
    let active = true;
    setLog(null);
    setError("");
    getMatchLog(matchKey, play)
      .then((loaded) => active && setLog(loaded))
      .catch((failure: Error) => active && setError(failure.message));
    return () => {
      active = false;
    };
  }, [matchKey, play]);

  return (
    <div className="match-logs">
      <p>
        <Link href="/match-logs">← 所有記錄</Link>
      </p>
      <ErrorText>{error}</ErrorText>
      {!log && !error && <p>載入中…</p>}
      {log && (
        <>
          <Card title={`${log.label}${log.play > 1 ? `（第 ${log.play} 次）` : ""}`}>
            <p className="log-facts">
              <span>開始：{formatStartedAt(log.startedAtMs)}</span>
              <span>長度：{formatMatchTime(log.durationMs)}</span>
              <a href={telemetryCsvUrl(log.key, log.play)} download>
                下載站位 CSV
              </a>
              <a href={telemetryCsvUrl(log.key, log.play, "score")} download>
                下載分數 CSV
              </a>
            </p>
            <Legend />
          </Card>
          <ScoreLog log={log} cursorMs={cursorMs} onCursor={setCursorMs} />
          {log.stations.map((track, station) => (
            <StationLog
              key={station}
              name={stationNames[station]}
              alliance={station < redStationCount ? "red" : "blue"}
              track={track}
              durationMs={log.durationMs}
              cursorMs={cursorMs}
              onCursor={setCursorMs}
            />
          ))}
        </>
      )}
    </div>
  );
}

function Legend() {
  return (
    <p className="log-legend">
      <Swatch tone="ok">連線／啟用</Swatch>
      <Swatch tone="error">斷線、急停或回報不符</Swatch>
      <Swatch tone="warn">Bypass</Swatch>
      <Swatch tone="accent">自動</Swatch>
      <Swatch tone="muted">DS 回報與場地一致</Swatch>
      <span>灰底為自動時段；橫軸為比賽秒數。</span>
    </p>
  );
}

interface CursorProps {
  cursorMs: number | null;
  onCursor: (timeMs: number | null) => void;
}

function ScoreLog({ log, cursorMs, onCursor }: { log: MatchLog } & CursorProps) {
  const lines = useMemo<LineRow[]>(() => {
    const highest = Math.max(minimumScoreScale, ...log.score.red, ...log.score.blue);
    return [
      {
        label: "分數",
        detail: `0–${highest}`,
        timeMs: log.score.timeMs,
        series: [
          { values: log.score.red, tone: "red" },
          { values: log.score.blue, tone: "blue" },
        ],
        maximum: highest,
      },
    ];
  }, [log]);
  const last = log.score.red.length - 1;
  const index = cursorMs === null || last < 0 ? last : nearestSample(log.score.timeMs, cursorMs);
  return (
    <Card
      title={
        <span className="log-heading">
          分數
          {index >= 0 && (
            <span className="log-readout">
              {cursorMs !== null && `${formatMatchTime(log.score.timeMs[index])}　`}
              <b className="log-red">{log.score.red[index]}</b> : <b className="log-blue">{log.score.blue[index]}</b>
            </span>
          )}
        </span>
      }
    >
      {last < 0 ? (
        <p>沒有分數記錄。</p>
      ) : (
        <Timeline
          durationMs={log.durationMs}
          shaded={[]}
          bands={[]}
          lines={lines}
          cursorMs={cursorMs}
          onCursor={onCursor}
        />
      )}
    </Card>
  );
}

/** The bands each station shows, top to bottom. */
const bandDefinitions: { label: string; flag: MatchLogFlag; tone: BandTone; gapsAreBad?: boolean }[] = [
  { label: "DS", flag: "ds", tone: "ok", gapsAreBad: true },
  { label: "Radio", flag: "radio", tone: "ok", gapsAreBad: true },
  { label: "RIO", flag: "rio", tone: "ok", gapsAreBad: true },
  { label: "機器人", flag: "robot", tone: "ok", gapsAreBad: true },
  { label: "啟用", flag: "enabled", tone: "ok" },
  { label: "自動", flag: "auto", tone: "accent" },
  { label: "E-stop", flag: "eStop", tone: "error" },
  { label: "A-stop", flag: "aStop", tone: "error" },
  { label: "Bypass", flag: "bypass", tone: "warn" },
];

function StationLog({
  name,
  alliance,
  track,
  durationMs,
  cursorMs,
  onCursor,
}: {
  name: string;
  alliance: "red" | "blue";
  track: StationTrack;
  durationMs: number;
} & CursorProps) {
  const charts = useMemo(() => stationCharts(track, durationMs), [track, durationMs]);
  if (track.team === 0 || track.timeMs.length === 0) {
    return (
      <section className={`card log-station log-station-${alliance} log-station-empty`}>
        <h2>{name}・未使用</h2>
      </section>
    );
  }
  return (
    <section className={`card log-station log-station-${alliance}`}>
      <h2 className="log-heading">
        {name}・{track.team}
        <StationReadout track={track} charts={charts} cursorMs={cursorMs} />
      </h2>
      <Timeline
        durationMs={durationMs}
        shaded={charts.autoSpans}
        bands={charts.bands}
        lines={charts.lines}
        cursorMs={cursorMs}
        onCursor={onCursor}
      />
    </section>
  );
}

interface StationCharts {
  bands: BandRow[];
  lines: LineRow[];
  autoSpans: BandRow["spans"];
  missed: number[];
  /** Whether each sample's DS report disagrees beyond its usual delay. */
  mismatches: boolean[];
}

function stationCharts(track: StationTrack, durationMs: number): StationCharts {
  const flagged = (flag: MatchLogFlag) => (index: number) => hasFlag(track.flags[index], flag);
  const bands: BandRow[] = bandDefinitions.map((definition) => ({
    label: definition.label,
    tone: definition.tone,
    gapsAreBad: definition.gapsAreBad,
    spans: spansWhere(track.timeMs, flagged(definition.flag), durationMs),
  }));
  const mismatches = dsReportMismatches(track);
  bands.push(
    {
      label: "DS 回報",
      tone: "muted",
      spans: spansWhere(
        track.timeMs,
        (index) => hasFlag(track.flags[index], "dsReportValid") && !mismatches[index],
        durationMs,
      ),
    },
    {
      label: "回報不符",
      tone: "error",
      spans: spansWhere(track.timeMs, (index) => mismatches[index], durationMs),
    },
  );

  const missed = missedPerSample(track);
  const tripScale = Math.max(minimumTripScaleMs, ...track.tripTimeMs);
  const missedScale = Math.max(minimumMissedScale, ...missed);
  const lines: LineRow[] = [
    {
      label: "電壓",
      detail: `0–${batteryScaleVolts} V`,
      timeMs: track.timeMs,
      // Without the robot there is no reading, so the line breaks instead of dropping to zero.
      series: [
        {
          values: track.batteryVolts.map((volts, index) =>
            hasFlag(track.flags[index], "robot") && volts > 0 ? volts : null,
          ),
          tone: "ok",
        },
      ],
      maximum: batteryScaleVolts,
    },
    {
      label: "往返",
      detail: `0–${tripScale} ms`,
      timeMs: track.timeMs,
      series: [{ values: track.tripTimeMs.map((trip, index) => (hasFlag(track.flags[index], "ds") ? trip : null)), tone: "accent" }],
      maximum: tripScale,
    },
    {
      label: "遺失封包",
      detail: `0–${missedScale}／次`,
      timeMs: track.timeMs,
      series: [{ values: missed, tone: "warn" }],
      maximum: missedScale,
    },
  ];
  return {
    bands,
    lines,
    autoSpans: spansWhere(track.timeMs, flagged("auto"), durationMs),
    missed,
    mismatches,
  };
}

/** The values at the cursor, or the station's worst readings when the mouse is elsewhere. */
function StationReadout({ track, charts, cursorMs }: { track: StationTrack; charts: StationCharts; cursorMs: number | null }) {
  if (cursorMs === null) {
    const connected = track.batteryVolts.filter((volts, index) => volts > 0 && hasFlag(track.flags[index], "robot"));
    const lowest = connected.length > 0 ? Math.min(...connected).toFixed(1) + " V" : "—";
    const missed = charts.missed.reduce((sum, count) => sum + count, 0);
    return (
      <span className="log-readout">
        最低電壓 {lowest}　最大往返 {Math.max(...track.tripTimeMs)} ms　遺失 {missed}
      </span>
    );
  }
  const index = nearestSample(track.timeMs, cursorMs);
  const flags = track.flags[index];
  const states = [
    hasFlag(flags, "robot") ? null : "機器人斷線",
    hasFlag(flags, "ds") ? null : "DS 斷線",
    hasFlag(flags, "eStop") ? "E-stop" : null,
    hasFlag(flags, "aStop") ? "A-stop" : null,
    hasFlag(flags, "bypass") ? "Bypass" : null,
    charts.mismatches[index] ? "回報不符" : null,
    track.wrongStation[index] ? `插在 ${track.wrongStation[index]}` : null,
  ].filter(Boolean);
  return (
    <span className="log-readout">
      {formatMatchTime(track.timeMs[index])}　電壓 {track.batteryVolts[index].toFixed(1)} V　往返{" "}
      {track.tripTimeMs[index]} ms　遺失 +{charts.missed[index]}
      {states.length > 0 && <b className="log-alert">　{states.join("・")}</b>}
    </span>
  );
}
