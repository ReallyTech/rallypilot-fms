import type { Route } from "../../routes";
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
  { path: "/event/wizard", label: "活動精靈", roles: ["admin", "scorekeeper"], page: Wizard },
  // Each step has its own URL, but only the wizard itself belongs in the menu.
  ...wizardSteps.map(({ step, roles }): Route => ({
    path: `/event/wizard/${step}`, label: step, roles, page: Wizard, hidden: true,
  })),
];
