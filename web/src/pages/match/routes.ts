import type { Route } from "../../routes";
import { RankingsPage } from "../event/EventPages";
import { MatchPlayPage } from "./MatchPlayPage";

export const matchRoutes: Route[] = [
  { path: "/match/play", label: "比賽控制", roles: [], page: MatchPlayPage },
  { path: "/rankings", label: "排名", roles: [], page: RankingsPage },
];
