import type { Route } from "../../routes";
import { ReportsPage } from "./ReportsPage";
export const reportRoutes: Route[] = [
  {
    path: "/reports",
    label: "報表",
    roles: ["admin", "fta", "scorekeeper", "head_ref", "referee"],
    page: ReportsPage,
  },
];
