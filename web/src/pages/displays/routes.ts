import type { Route } from "../../routes";
import { Supervision } from "./Supervision";
import { TeamSignsPage } from "../teamsigns/TeamSignsPage";
export const displayRoutes: Route[] = [
  { path: "/displays", label: "顯示器", roles: ["admin", "fta", "scorekeeper"], page: Supervision },
  { path: "/teamsigns", label: "站位看板", roles: ["admin", "fta", "scorekeeper"], page: TeamSignsPage },
];
