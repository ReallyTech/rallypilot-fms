import type { Route } from "../../routes";
import { HeadRefereePage } from "./HeadRefereePage";
import { ScoringPage } from "./ScoringPage";

export const refereeRoutes: Route[] = [
  { path: "/referee/scoring", label: "裁判計分", roles: ["referee", "head_ref", "scorekeeper"], page: ScoringPage },
  { path: "/referee/head", label: "主裁判", roles: ["head_ref"], page: HeadRefereePage },
];
