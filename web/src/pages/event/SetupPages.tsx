import { useEffect, useState } from "react";
import { apiGet } from "../../api";
import type { PageProps } from "../../routes";
import { useQueryParam } from "../../router";
import { can } from "../../ui";
import { BreakControl } from "../alliance/BreakControl";
import { PlannedBreaks } from "../alliance/PlannedBreaks";
import { AwardsManager } from "./AwardsManager";
import { LowerThirdsManager } from "./LowerThirdsManager";
import { PlayoffSchedule } from "./PlayoffSchedule";
import { ScheduleBuilder } from "./ScheduleBuilder";
import { TeamsManager } from "./TeamsManager";
import { Activate } from "./Wizard";

/**
 * Each setup job also has a page of its own in the menu, so changing one thing mid-event
 * does not mean walking through the wizard again.
 */
export function TeamsSetupPage() {
  return <TeamsManager />;
}

const scheduleTypes = [
  { type: "practice", label: "練習賽" },
  { type: "qualification", label: "資格賽" },
  { type: "playoff", label: "聯盟賽" },
];

export function ScheduleSetupPage({ user }: PageProps) {
  const [matchType, setMatchType] = useQueryParam("type", "qualification");
  const [teamCount, setTeamCount] = useState(0);
  const [allianceSize, setAllianceSize] = useState(3);
  useEffect(() => {
    Promise.all([
      apiGet<{ teams: unknown[] }>("/api/v1/teams"),
      apiGet<{ teamsPerAlliance: number }>("/api/v1/event"),
    ])
      .then(([teams, settings]) => {
        setTeamCount(teams.teams.length);
        setAllianceSize(settings.teamsPerAlliance);
      })
      .catch(() => undefined);
  }, []);
  // Only an administrator builds schedules; everyone else here follows the playoffs.
  const admin = can(user, "admin");
  if (!admin) return <PlayoffSchedule canEdit={can(user, "scorekeeper")} />;
  return (
    <>
      <nav className="tabs" aria-label="賽程類型">
        {scheduleTypes.map(({ type, label }) => (
          <button
            key={type}
            className={matchType === type ? "tab current" : "tab"}
            aria-current={matchType === type ? "page" : undefined}
            onClick={() => setMatchType(type)}
          >
            {label}
          </button>
        ))}
      </nav>
      {matchType === "playoff" ? (
        <PlayoffSchedule canEdit={can(user, "admin", "scorekeeper")} />
      ) : (
        <>
          <ScheduleBuilder key={matchType} matchType={matchType} teamCount={teamCount} allianceSize={allianceSize} />
          <Activate />
        </>
      )}
    </>
  );
}

/** The old address of the playoff page, which now lives under 賽程. */
export function PlayoffsSetupPage({ user }: PageProps) {
  return <PlayoffSchedule canEdit={can(user, "admin", "scorekeeper")} />;
}

export function AwardsSetupPage({ user }: PageProps) {
  return <AwardsManager editable={can(user, "admin", "scorekeeper")} canUpload={can(user, "admin", "scorekeeper")} />;
}

export function LowerThirdsPage() {
  return <LowerThirdsManager />;
}

export function BreaksPage({ user }: PageProps) {
  return (
    <div className="split-layout">
      <div className="split-main">
        <PlannedBreaks canEdit={can(user, "scorekeeper")} />
      </div>
      <div className="split-side">
        <BreakControl canRun={can(user, "scorekeeper", "fta")} />
      </div>
    </div>
  );
}
