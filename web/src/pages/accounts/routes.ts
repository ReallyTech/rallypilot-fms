import type { Route } from "../../routes";
import { AccountsPage } from "./AccountsPage";

/** Administrative account management is visible only to administrators. */
export const accountRoutes: Route[] = [
  { path: "/accounts", label: "帳號", roles: ["admin"], page: AccountsPage, hidden: true },
];
