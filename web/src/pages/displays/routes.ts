import type { Route } from "../../routes";
import { Supervision } from "./Supervision";
export const displayRoutes: Route[] = [
  { path: "/displays", label: "顯示器", roles: ["admin", "fta", "scorekeeper"], page: Supervision },
];
