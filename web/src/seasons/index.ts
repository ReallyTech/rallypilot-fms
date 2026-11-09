import type { ComponentType } from "react";
import type { AllianceName, AllianceTotals, LiveScore } from "../field";
import { Frc2026ScoreInputs, frc2026Summary } from "./frc2026/ScoreInputs";
import { GenericScoreInputs, genericSummary } from "./generic/ScoreInputs";

/** What a season's score inputs receive. Send runs one of the game's commands. */
export interface ScoreInputProps {
  alliance: AllianceName;
  score: LiveScore;
  teams: number[];
  busy: boolean;
  send: (command: string, args: Record<string, unknown>) => void;
}

/** A season's screens. Add one entry per season package in internal/season. */
export interface SeasonScreens {
  ScoreInputs: ComponentType<ScoreInputProps>;
  /** A one-line reading of an alliance's totals, for operators. */
  summary: (totals: AllianceTotals) => string;
}

const seasons: Record<string, SeasonScreens> = {
  frc2026: { ScoreInputs: Frc2026ScoreInputs, summary: frc2026Summary },
  generic: { ScoreInputs: GenericScoreInputs, summary: genericSummary },
};

export function seasonScreens(id: string | undefined): SeasonScreens | undefined {
  return id ? seasons[id] : undefined;
}
