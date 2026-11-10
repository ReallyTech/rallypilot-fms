import { useEffect, useState } from "react";
import { apiGet } from "../../api";
import type { PageProps } from "../../routes";
import { Link, useQueryParam } from "../../router";
import { Card, can } from "../../ui";
import { BreakControl } from "../alliance/BreakControl";
import { PlayoffsPage, SettingsPage, TeamsPage } from "./EventPages";
import { Activate, Awards, LogoForm, RemoveTeam, Schedule, TeamCsvImport } from "./Wizard";

/**
 * Each setup job also has a page of its own in the menu, so changing one thing mid-event
 * does not mean walking through the wizard again.
 */
export function EventSettingsPage() {
  return (
    <>
      <SettingsPage />
      <LogoForm />
    </>
  );
}

export function TeamsSetupPage() {
  return (
    <>
      <TeamsPage />
      <TeamCsvImport />
      <RemoveTeam />
    </>
  );
}

const scheduleTypes = [
  { type: "practice", label: "練習賽" },
  { type: "qualification", label: "資格賽" },
];

export function ScheduleSetupPage() {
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
      <Schedule key={matchType} matchType={matchType} teamCount={teamCount} allianceSize={allianceSize} />
      <Activate />
    </>
  );
}

export function PlayoffsSetupPage() {
  return (
    <>
      <Card>
        <p>
          選完聯盟後在這裡建立季後賽。<Link href="/alliance/selection">前往聯盟選擇</Link>
        </p>
      </Card>
      <PlayoffsPage />
    </>
  );
}

export function AwardsSetupPage({ user }: PageProps) {
  return <Awards editable={can(user, "admin")} />;
}

export function BreaksPage({ user }: PageProps) {
  return <BreakControl canRun={can(user, "scorekeeper", "fta")} />;
}
