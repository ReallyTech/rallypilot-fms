import type { Route } from "../../routes";
import {
  AwardsSetupPage,
  BreaksPage,
  EventSettingsPage,
  PlayoffsSetupPage,
  ScheduleSetupPage,
  TeamsSetupPage,
} from "./SetupPages";
import { Wizard } from "./Wizard";

const wizardSteps: { step: string; roles: Route["roles"] }[] = [
  { step: "settings", roles: ["admin"] },
  { step: "teams", roles: ["admin"] },
  { step: "practice", roles: ["admin"] },
  { step: "qualification", roles: ["admin"] },
  { step: "activate", roles: ["admin"] },
  { step: "playoffs", roles: ["admin", "scorekeeper"] },
  { step: "awards", roles: ["admin", "scorekeeper"] },
];

export const eventRoutes: Route[] = [
  { path: "/settings", label: "設定", roles: ["admin"], page: EventSettingsPage },
  { path: "/event/wizard", label: "設定精靈", roles: ["admin", "scorekeeper"], page: Wizard },
  // Each step has its own URL, but only the wizard itself belongs in the menu.
  ...wizardSteps.map(({ step, roles }): Route => ({
    path: `/event/wizard/${step}`, label: step, roles, page: Wizard, hidden: true,
  })),
  { path: "/event/teams", label: "隊伍", roles: ["admin"], page: TeamsSetupPage },
  { path: "/event/schedule", label: "賽程", roles: ["admin"], page: ScheduleSetupPage },
  { path: "/event/playoffs", label: "季後賽", roles: ["admin", "scorekeeper"], page: PlayoffsSetupPage },
  { path: "/event/awards", label: "獎項", roles: ["admin", "scorekeeper"], page: AwardsSetupPage },
  { path: "/event/breaks", label: "休息時段", roles: ["scorekeeper", "fta"], page: BreaksPage },
];
