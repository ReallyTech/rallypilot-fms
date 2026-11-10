import { memo, type MouseEvent, type ReactNode } from "react";
import type { Span } from "./samples";

/** Charts draw in a fixed coordinate space and stretch to the page width. */
const chartWidth = 1000;
const chartHeight = 100;
/** Axis label spacings to choose from, so short test matches still get several labels. */
const tickSpacingsMs = [1_000, 2_000, 5_000, 10_000, 15_000, 30_000];
const minimumTickCount = 5;

/** How a band colours its spans; the CSS gives each tone its colour. */
export type BandTone = "ok" | "accent" | "warn" | "error" | "muted";

export interface BandRow {
  label: string;
  spans: Span[];
  tone: BandTone;
  /** Tints the whole row red, so gaps between spans read as a lost link. */
  gapsAreBad?: boolean;
}

export interface LineSeries {
  /** One value per time; null leaves a gap. */
  values: (number | null)[];
  tone: "ok" | "accent" | "red" | "blue" | "warn";
}

export interface LineRow {
  label: string;
  /** Shown under the label, such as the scale. */
  detail: string;
  timeMs: number[];
  series: LineSeries[];
  maximum: number;
}

const toX = (timeMs: number, durationMs: number) => (timeMs / durationMs) * chartWidth;

/** On/off states as coloured stretches along the match. */
const Band = memo(function Band({ row, durationMs }: { row: BandRow; durationMs: number }) {
  return (
    <svg
      className={`log-band${row.gapsAreBad ? " log-band-gaps" : ""}`}
      viewBox={`0 0 ${chartWidth} 1`}
      preserveAspectRatio="none"
      aria-hidden="true"
    >
      {row.spans.map((span) => (
        <rect
          key={span.startMs}
          className={`log-tone-${row.tone}`}
          x={toX(span.startMs, durationMs)}
          width={Math.max(toX(span.endMs - span.startMs, durationMs), 1)}
          y={0}
          height={1}
        />
      ))}
    </svg>
  );
});

/** Builds an SVG path that breaks wherever a value is missing. */
function linePath(timeMs: number[], values: (number | null)[], maximum: number, durationMs: number): string {
  const commands: string[] = [];
  let drawing = false;
  values.forEach((value, index) => {
    if (value === null) {
      drawing = false;
      return;
    }
    const x = toX(timeMs[index], durationMs).toFixed(1);
    const y = (chartHeight - (Math.min(value, maximum) / maximum) * chartHeight).toFixed(1);
    commands.push(`${drawing ? "L" : "M"}${x} ${y}`);
    drawing = true;
  });
  return commands.join("");
}

/** Numbers over the match as lines on a shared scale from zero. */
const Lines = memo(function Lines({ row, durationMs }: { row: LineRow; durationMs: number }) {
  return (
    <svg className="log-lines" viewBox={`0 0 ${chartWidth} ${chartHeight}`} preserveAspectRatio="none" aria-hidden="true">
      <line className="log-grid-line" x1={0} x2={chartWidth} y1={chartHeight / 2} y2={chartHeight / 2} />
      {row.series.map((series, index) => (
        <path
          key={index}
          className={`log-line log-stroke-${series.tone}`}
          d={linePath(row.timeMs, series.values, row.maximum, durationMs)}
        />
      ))}
    </svg>
  );
});

/** Match time labels in seconds, as widely spaced as still gives several labels. */
function TimeAxis({ durationMs }: { durationMs: number }) {
  const spacingMs =
    [...tickSpacingsMs].reverse().find((spacing) => durationMs / spacing >= minimumTickCount) ?? tickSpacingsMs[0];
  const ticks: number[] = [];
  for (let timeMs = 0; timeMs <= durationMs; timeMs += spacingMs) ticks.push(timeMs);
  return (
    <div className="log-axis" aria-hidden="true">
      {ticks.map((timeMs) => (
        <span key={timeMs} style={{ left: `${(timeMs / durationMs) * 100}%` }}>
          {Math.round(timeMs / 1000)}
        </span>
      ))}
    </div>
  );
}

/**
 * Lines up bands and line charts on one time axis, with a cursor that follows
 * the mouse. Charts only redraw when their data changes, not as the cursor moves.
 */
export function Timeline({
  durationMs,
  shaded,
  bands,
  lines,
  cursorMs,
  onCursor,
}: {
  durationMs: number;
  /** Stretches drawn behind every row, such as autonomous. */
  shaded: Span[];
  bands: BandRow[];
  lines: LineRow[];
  cursorMs: number | null;
  onCursor: (timeMs: number | null) => void;
}) {
  const span = Math.max(durationMs, 1);
  function follow(event: MouseEvent<HTMLDivElement>) {
    const bounds = event.currentTarget.getBoundingClientRect();
    const fraction = Math.min(Math.max((event.clientX - bounds.left) / bounds.width, 0), 1);
    onCursor(fraction * span);
  }
  return (
    <div className="log-timeline">
      <div className="log-labels">
        {bands.map((row) => (
          <span key={row.label} className="log-band-label">
            {row.label}
          </span>
        ))}
        {lines.map((row) => (
          <span key={row.label} className="log-line-label">
            {row.label}
            <small>{row.detail}</small>
          </span>
        ))}
      </div>
      <div className="log-plots" onMouseMove={follow} onMouseLeave={() => onCursor(null)}>
        {shaded.map((stretch) => (
          <Shade key={stretch.startMs} stretch={stretch} durationMs={span} />
        ))}
        {bands.map((row) => (
          <Band key={row.label} row={row} durationMs={span} />
        ))}
        {lines.map((row) => (
          <Lines key={row.label} row={row} durationMs={span} />
        ))}
        <TimeAxis durationMs={span} />
        {cursorMs !== null && <div className="log-cursor" style={{ left: `${(cursorMs / span) * 100}%` }} />}
      </div>
    </div>
  );
}

function Shade({ stretch, durationMs }: { stretch: Span; durationMs: number }) {
  return (
    <div
      className="log-shade"
      style={{
        left: `${(stretch.startMs / durationMs) * 100}%`,
        width: `${((stretch.endMs - stretch.startMs) / durationMs) * 100}%`,
      }}
    />
  );
}

/** A small legend chip for a tone. */
export function Swatch({ tone, children }: { tone: BandTone; children: ReactNode }) {
  return (
    <span className="log-swatch">
      <i className={`log-fill-${tone}`} />
      {children}
    </span>
  );
}
