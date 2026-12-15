import type { Route } from "../../routes";
import { HeadRefereePage } from "./HeadRefereePage";
import { RefereePage } from "./RefereePage";
import { BlueScoringPage, RedScoringPage } from "./ScoringPage";

/** The four tablets beside the field, each limited to the people who use it. */
export const refereeRoutes: Route[] = [
  { path: "/referee/head", label: "主裁判", roles: ["head_ref"], page: HeadRefereePage },
  { path: "/referee/fouls", label: "裁判", roles: ["referee", "head_ref", "scorekeeper"], page: RefereePage },
  {
    path: "/referee/scoring/red",
    label: "紅記分員",
    roles: ["scorer", "head_ref", "scorekeeper"],
    page: RedScoringPage,
    alliance: "red",
  },
  {
    path: "/referee/scoring/blue",
    label: "藍記分員",
    roles: ["scorer", "head_ref", "scorekeeper"],
    page: BlueScoringPage,
    alliance: "blue",
  },
];
