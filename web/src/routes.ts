import type { ComponentType } from "react";
import type { Role, User } from "./api";

export interface PageProps {
  user: User | null;
}

/** One operator page. Each has its own URL, so a reload stays on it. */
export interface Route {
  path: string;
  label: string;
  /** Who sees this page. Empty means everyone logged in. */
  roles: Role[];
  page: ComponentType<PageProps>;
  /** Reachable by URL but left out of the main menu. */
  hidden?: boolean;
  /** A scoring page for one side, which a scorer bound to the other side does not see. */
  alliance?: "red" | "blue";
}
