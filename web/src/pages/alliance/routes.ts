import type { Route } from "../../routes";
import { SelectionPage } from "./SelectionPage";

export const allianceRoutes: Route[] = [
  { path: "/alliance/selection", label: "聯盟選擇", roles: ["scorekeeper", "fta", "head_ref"], page: SelectionPage },
];
