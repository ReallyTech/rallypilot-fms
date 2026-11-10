import type { Route } from "../../routes";
import { HeadRefereePage } from "./HeadRefereePage";
import { ScoringPage } from "./ScoringPage";

import { RefereePage } from "./RefereePage";

/** Referee screens separated by scoring permissions. */
export const refereeRoutes: Route[] = [
  {
    path: "/referee/scoring",
    label: "人工記分",
    roles: ["scorer", "head_ref", "scorekeeper"],
    page: ScoringPage,
  },
  { path: "/referee/fouls", label: "裁判", roles: ["referee", "head_ref", "scorekeeper"], page: RefereePage },
  { path: "/referee/head", label: "主裁判", roles: ["head_ref"], page: HeadRefereePage },
];
