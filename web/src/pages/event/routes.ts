import type { Route } from "../../routes";
import { PlayoffsPage, SchedulePage, SettingsPage, TeamsPage } from "./EventPages";

export const eventRoutes: Route[] = [
  { path: "/event/settings", label: "活動設定", roles: ["admin"], page: SettingsPage },
  { path: "/event/teams", label: "隊伍", roles: ["admin"], page: TeamsPage },
  { path: "/event/schedule", label: "賽程", roles: ["admin"], page: SchedulePage },
  { path: "/event/playoffs", label: "季後賽", roles: ["scorekeeper"], page: PlayoffsPage },
];
