// To add a season: create a folder here exporting ScoreInputs, TabletPanel and a
// summary, then add one entry to `seasons` below.
import type { ComponentType } from "react";
import type { AllianceName, AllianceTotals, LiveScore, MatchState } from "../field";
import { Frc2026ScoreInputs, frc2026Summary } from "./frc2026/ScoreInputs";
import { Frc2026RefereeSummary, Frc2026TabletPanel } from "./frc2026/TabletPanel";
import { GenericScoreInputs, genericSummary } from "./generic/ScoreInputs";
import { GenericTabletPanel } from "./generic/TabletPanel";

/** What a season's score inputs receive. Send runs one of the game's commands. */
export interface ScoreInputProps {
  alliance: AllianceName;
  score: LiveScore;
  teams: number[];
  busy: boolean;
  send: (command: string, args: Record<string, unknown>) => void;
}

export interface TabletPanelProps extends ScoreInputProps {
  /** The match phase now running, so the current period can stand out. */
  phase?: string;
  /** Time left in that phase. */
  phaseSecondsRemaining?: number;
  stage: MatchState["stage"];
}

/** What a season's summary for the head referee receives. */
export interface RefereeSummaryProps {
  alliance: AllianceName;
  score: LiveScore;
  teams: number[];
}

/** A season's screens. Add one entry per season package in internal/season. */
export interface SeasonScreens {
  /** The compact form on the operator's score tab. */
  ScoreInputs: ComponentType<ScoreInputProps>;
  /** One alliance's full layout on a scorer's tablet. */
  TabletPanel: ComponentType<TabletPanelProps>;
  /** The head referee's reading of one alliance; without it the panel shows the summary line. */
  RefereeSummary?: ComponentType<RefereeSummaryProps>;
  /** A one-line reading of an alliance's totals, for operators. */
  summary: (totals: AllianceTotals) => string;
}

const seasons: Record<string, SeasonScreens> = {
  frc2026: {
    ScoreInputs: Frc2026ScoreInputs,
    TabletPanel: Frc2026TabletPanel,
    RefereeSummary: Frc2026RefereeSummary,
    summary: frc2026Summary,
  },
  generic: { ScoreInputs: GenericScoreInputs, TabletPanel: GenericTabletPanel, summary: genericSummary },
};

export function seasonScreens(id: string | undefined): SeasonScreens | undefined {
  return id ? seasons[id] : undefined;
}
