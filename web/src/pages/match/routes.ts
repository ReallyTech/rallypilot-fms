import type { Route } from "../../routes";
import { RankingsPage } from "../rankings/RankingsPage";
import { MatchPlayPage } from "./MatchPlayPage";
import { MatchReviewPage } from "./MatchReviewPage";
import { FieldMonitorPage } from "./MatchExtras";
import { ServiceStatusPage, statusPath } from "../status/ServiceStatus";
export const matchRoutes: Route[] = [
  { path: "/match/play", label: "比賽控制", roles: ["fta", "scorekeeper", "head_ref"], page: MatchPlayPage },
  { path: "/match/review", label: "比賽審查", roles: ["scorekeeper", "admin"], page: MatchReviewPage },
  { path: "/match/monitor", label: "場地監控", roles: ["fta", "admin"], page: FieldMonitorPage },
  { path: statusPath, label: "服務狀態", roles: ["fta", "scorekeeper", "admin"], page: ServiceStatusPage },
  { path: "/rankings", label: "排名", roles: [], page: RankingsPage },
];
