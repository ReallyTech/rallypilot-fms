import type { Route } from "../../routes";
import { DevicesPage } from "./DevicesPage";
import { WpaKeysPage } from "./WpaKeysPage";
import { SettingsTabsPage } from "../settings/SettingsTabsPage";
export const deviceRoutes: Route[] = [
  { path: "/settings", label: "設定", roles: ["admin", "fta"], page: SettingsTabsPage },
  // The old addresses still work; the menu now reaches both through the settings tabs.
  { path: "/devices", label: "場地設備", roles: ["admin", "fta"], page: DevicesPage, hidden: true },
  { path: "/devices/wpa-keys", label: "WPA 金鑰", roles: ["admin", "fta"], page: WpaKeysPage, hidden: true },
];
