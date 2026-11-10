import type { Route } from "../../routes";
import { PublishingPage } from "./PublishingPage";
export const publishingRoutes: Route[] = [
  { path: "/publishing", label: "上傳", roles: ["admin", "scorekeeper"], page: PublishingPage, hidden: true },
];
