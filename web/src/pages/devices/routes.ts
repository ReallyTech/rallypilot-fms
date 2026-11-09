import type { Route } from "../../routes";
import { DevicesPage } from "./DevicesPage";
import { WpaKeysPage } from "./WpaKeysPage";
export const deviceRoutes: Route[] = [
  { path: "/devices", label: "場地設備", roles: ["admin", "fta"], page: DevicesPage },
  { path: "/devices/wpa-keys", label: "WPA 金鑰", roles: ["admin", "fta"], page: WpaKeysPage },
];
