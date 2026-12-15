import type { Route } from "../../routes";
import {
  AwardsSetupPage,
  BreaksPage,
  LowerThirdsPage,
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
  { step: "ready", roles: ["admin"] },
  { step: "activate", roles: ["admin"] },
  { step: "playoffs", roles: ["admin", "scorekeeper"] },
  { step: "awards", roles: ["admin", "scorekeeper"] },
];

export const eventRoutes: Route[] = [
  { path: "/event/wizard", label: "設定精靈", roles: ["admin", "scorekeeper"], page: Wizard },
  // Each step has its own URL, but only the wizard itself belongs in the menu.
  ...wizardSteps.map(({ step, roles }): Route => ({
    path: `/event/wizard/${step}`, label: step, roles, page: Wizard, hidden: true,
  })),
  { path: "/event/teams", label: "隊伍", roles: ["admin"], page: TeamsSetupPage },
  { path: "/event/schedule", label: "賽程", roles: ["scorekeeper", "fta", "head_ref"], page: ScheduleSetupPage },
  // The playoff schedule now lives under 賽程; the old address still opens it.
  { path: "/event/playoffs", label: "聯盟賽", roles: ["admin", "scorekeeper"], page: PlayoffsSetupPage, hidden: true },
  { path: "/event/awards", label: "獎項", roles: ["admin", "scorekeeper"], page: AwardsSetupPage },
  { path: "/event/lower-thirds", label: "字幕", roles: ["admin", "scorekeeper"], page: LowerThirdsPage },
  { path: "/event/breaks", label: "休息時段", roles: ["scorekeeper", "fta"], page: BreaksPage },
];
