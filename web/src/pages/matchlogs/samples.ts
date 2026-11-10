import type { StationTrack } from "../../api";

/** The bits of StationTrack.flags, in the same order as the server's telemetry flags. */
export const matchLogFlags = {
  ds: 1 << 0,
  radio: 1 << 1,
  rio: 1 << 2,
  robot: 1 << 3,
  auto: 1 << 4,
  enabled: 1 << 5,
  eStop: 1 << 6,
  aStop: 1 << 7,
  bypass: 1 << 8,
  dsReportValid: 1 << 9,
  dsReportAuto: 1 << 10,
  dsReportTeleop: 1 << 11,
  dsReportEnabled: 1 << 12,
} as const;

export type MatchLogFlag = keyof typeof matchLogFlags;

export const hasFlag = (flags: number, flag: MatchLogFlag) => (flags & matchLogFlags[flag]) !== 0;

/**
 * Reports whether the Driver Station disagrees with what the field commanded.
 * Its auto bit only matters while enabled: between periods a disabled robot may
 * report either mode.
 */
export function dsReportDisagrees(flags: number): boolean {
  if (!hasFlag(flags, "dsReportValid")) return false;
  const enabled = hasFlag(flags, "enabled");
  if (hasFlag(flags, "dsReportEnabled") !== enabled) return true;
  return enabled && hasFlag(flags, "dsReportAuto") !== hasFlag(flags, "auto");
}

/**
 * The Driver Station reports its mode a little after the field changes it, so
 * a disagreement this soon after the field enables, disables or changes period
 * is the report catching up, not a fault.
 */
const dsReportLagMs = 1000;

/** Marks the samples where the Driver Station's report disagrees beyond its usual delay. */
export function dsReportMismatches(track: StationTrack): boolean[] {
  const fieldMode = (flags: number) => flags & (matchLogFlags.enabled | matchLogFlags.auto);
  // The match starts by enabling robots, which counts as a change.
  let lastChangeMs = track.timeMs[0] ?? 0;
  return track.flags.map((flags, index) => {
    if (index > 0 && fieldMode(flags) !== fieldMode(track.flags[index - 1])) {
      lastChangeMs = track.timeMs[index];
    }
    return dsReportDisagrees(flags) && track.timeMs[index] - lastChangeMs >= dsReportLagMs;
  });
}

/** A stretch of match time, in milliseconds, where something held. */
export interface Span {
  startMs: number;
  endMs: number;
}

/** Joins consecutive samples that pass the test; each sample lasts until the next one. */
export function spansWhere(timeMs: number[], passes: (index: number) => boolean, endMs: number): Span[] {
  const spans: Span[] = [];
  let openSince: number | null = null;
  for (let index = 0; index < timeMs.length; index++) {
    if (passes(index)) {
      openSince ??= timeMs[index];
    } else if (openSince !== null) {
      spans.push({ startMs: openSince, endMs: timeMs[index] });
      openSince = null;
    }
  }
  if (openSince !== null) spans.push({ startMs: openSince, endMs });
  return spans;
}

/**
 * Turns the Driver Station's running missed packet count into packets missed
 * per sample. The count restarts when the Driver Station reconnects, and the
 * first sample includes packets missed before the match, so neither counts.
 */
export function missedPerSample(track: StationTrack): number[] {
  return track.missedPackets.map((count, index) => {
    if (index === 0) return 0;
    const previous = track.missedPackets[index - 1];
    return count >= previous ? count - previous : count;
  });
}

/** Finds the sample nearest to a match time; timeMs must be sorted. */
export function nearestSample(timeMs: number[], targetMs: number): number {
  let low = 0;
  let high = timeMs.length - 1;
  while (low < high) {
    const middle = (low + high) >> 1;
    if (timeMs[middle] < targetMs) low = middle + 1;
    else high = middle;
  }
  if (low > 0 && targetMs - timeMs[low - 1] < timeMs[low] - targetMs) return low - 1;
  return low;
}

const millisecondsPerSecond = 1000;
const secondsPerMinute = 60;

/** Formats match time as m:ss.s. */
export function formatMatchTime(timeMs: number): string {
  const totalSeconds = Math.max(0, timeMs) / millisecondsPerSecond;
  const minutes = Math.floor(totalSeconds / secondsPerMinute);
  const seconds = (totalSeconds - minutes * secondsPerMinute).toFixed(1).padStart(4, "0");
  return `${minutes}:${seconds}`;
}

/** Formats a wall-clock start time, or a dash when it was not recorded. */
export function formatStartedAt(startedAtMs: number | undefined): string {
  return startedAtMs ? new Date(startedAtMs).toLocaleString() : "—";
}
