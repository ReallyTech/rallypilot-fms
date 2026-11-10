import {
  Activity,
  Award,
  Calculator,
  CalendarDays,
  ChartLine,
  CirclePlay,
  ClipboardCheck,
  Coffee,
  FileText,
  Flag,
  Gavel,
  Handshake,
  KeyRound,
  ListOrdered,
  Monitor,
  Router,
  Settings,
  ShieldCheck,
  Trophy,
  Upload,
  Users,
  WandSparkles,
  type LucideIcon,
} from "lucide-react";

/** One link in the side menu. Its page and roles come from the route with the same path. */
export interface MenuItem {
  path: string;
  label: string;
  icon: LucideIcon;
}

export interface MenuGroup {
  title: string;
  items: MenuItem[];
}

/** A display opened in a new tab, for a look at what that screen shows. */
export interface DisplayPreview {
  label: string;
  type: string;
  params?: Record<string, string>;
}

/** The side menu, grouped the way the field crew works through an event. */
export const menuGroups: MenuGroup[] = [
  {
    title: "比賽",
    items: [
      { path: "/match/play", label: "比賽控制", icon: CirclePlay },
      { path: "/match/review", label: "比賽審查", icon: ClipboardCheck },
      { path: "/match/monitor", label: "場地監控", icon: Activity },
      { path: "/match-logs", label: "比賽記錄", icon: ChartLine },
      { path: "/rankings", label: "排名", icon: ListOrdered },
      { path: "/alliance/selection", label: "聯盟選擇", icon: Handshake },
    ],
  },
  {
    title: "設定",
    items: [
      { path: "/settings", label: "設定", icon: Settings },
      { path: "/event/wizard", label: "設定精靈", icon: WandSparkles },
      { path: "/event/teams", label: "隊伍", icon: Users },
      { path: "/event/schedule", label: "賽程", icon: CalendarDays },
      { path: "/event/playoffs", label: "季後賽", icon: Trophy },
      { path: "/event/awards", label: "獎項", icon: Award },
      { path: "/event/breaks", label: "休息時段", icon: Coffee },
      { path: "/devices", label: "場地設備", icon: Router },
      { path: "/publishing", label: "上傳", icon: Upload },
    ],
  },
  {
    title: "面板",
    items: [
      { path: "/referee/head", label: "主裁判", icon: Gavel },
      { path: "/referee/fouls", label: "裁判", icon: Flag },
      { path: "/referee/scoring", label: "人工記分", icon: Calculator },
    ],
  },
  {
    title: "輸出",
    items: [{ path: "/reports", label: "報表與匯出", icon: FileText }],
  },
  {
    title: "系統",
    items: [
      { path: "/devices/wpa-keys", label: "WPA 金鑰", icon: KeyRound },
      { path: "/accounts", label: "帳號與稽核", icon: ShieldCheck },
    ],
  },
];

/** The displays submenu sits in the output group, after the reports. */
export const displaysMenuGroup = "輸出";
export const displaysMenuIcon = Monitor;
export const displayManagementPath = "/displays";

export const displayPreviews: DisplayPreview[] = [
  { label: "觀眾螢幕", type: "audience" },
  { label: "播報員", type: "announcer" },
  { label: "排名", type: "rankings" },
  { label: "季後賽對戰表", type: "bracket" },
  { label: "排隊", type: "queueing" },
  { label: "場地監控（FTA）", type: "field_monitor" },
  { label: "站位螢幕", type: "station", params: { station: "R1" } },
];

/** Opens a display without registering it, so a preview never waits for assignment. */
export function displayPreviewAddress(preview: DisplayPreview): string {
  const query = new URLSearchParams(preview.params ?? {});
  query.set("type", preview.type);
  return `/display/preview?${query}`;
}

/** Finds the menu group and item for a path, for the page heading. */
export function findMenuItem(path: string): { group: string; item: MenuItem } | null {
  if (path === displayManagementPath) {
    return { group: "輸出 / 顯示器", item: { path, label: "管理與指派", icon: Monitor } };
  }
  for (const group of menuGroups) {
    const item = group.items.find((candidate) => candidate.path === path);
    if (item) return { group: group.title, item };
  }
  // A page below a menu item, such as one wizard step, takes that item's heading.
  for (const group of menuGroups) {
    const item = group.items.find((candidate) => path.startsWith(candidate.path + "/"));
    if (item) return { group: group.title, item };
  }
  return null;
}
