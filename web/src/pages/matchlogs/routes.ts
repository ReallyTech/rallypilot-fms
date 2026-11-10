import type { Route } from "../../routes";
import { MatchLogsPage } from "./MatchLogsPage";

/** Match logs show team connection details, so only field staff see them. */
export const matchLogRoutes: Route[] = [
  { path: "/match-logs", label: "比賽記錄", roles: ["admin", "fta", "scorekeeper"], page: MatchLogsPage },
];
