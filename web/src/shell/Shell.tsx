import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  ChevronRight,
  CircleUser,
  ExternalLink,
  KeyRound,
  LogOut,
  Menu,
  Moon,
  Sun,
  TriangleAlert,
} from "lucide-react";
import { apiGet, logout, type User } from "../api";
import { useField, type FieldSnapshot } from "../field";
import { phaseLabel } from "../phaseLabels";
import { Link } from "../router";
import type { Route } from "../routes";
import { roleLabels } from "../ui";
import {
  displayManagementPath,
  displayPreviewAddress,
  displayPreviews,
  displaysMenuGroup,
  displaysMenuIcon as DisplaysIcon,
  findMenuItem,
  menuGroups,
} from "./navigation";
import { useSidebarCollapsed, useTheme } from "./theme";
import "./shell.css";
import { translate } from "../messages";
import { serviceName, serviceStateText, useServiceStatus, watchesServices, type ServiceStatus } from "../pages/status/ServiceStatus";
import { matchName } from "../matchName";

const serviceWarningPollMs = 5000;

/** Narrow windows hide the menu until it is opened, so pages keep their full width. */
const narrowWindowQuery = "(max-width: 900px)";
const panelPathPrefix = "/referee/";

interface ShellProps {
  user: User;
  pathname: string;
  routes: Route[];
  onLogout: () => void;
  onChangePassword: () => void;
  children: ReactNode;
}

/** The console frame: a thin top bar, a grouped side menu and the page. */
export function Shell({ user, pathname, routes, onLogout, onChangePassword, children }: ShellProps) {
  const [theme, toggleTheme] = useTheme();
  const [collapsed, toggleCollapsed] = useSidebarCollapsed();
  const [menuOpen, setMenuOpen] = useState(false);
  const allowedPaths = new Set(routes.map((route) => route.path));
  const heading = findMenuItem(pathname);
  const currentRoute = routes.find((route) => route.path === pathname);

  // Referee and scoring panels run on tablets and need the whole width: the menu
  // stays out of the way until it is opened.
  const panelMode = pathname.startsWith(panelPathPrefix);

  // Choosing a page on a narrow window closes the menu again.
  useEffect(() => setMenuOpen(false), [pathname]);

  function toggleMenu() {
    if (panelMode || matchMedia(narrowWindowQuery).matches) setMenuOpen((open) => !open);
    else toggleCollapsed();
  }

  return (
    <div
      className={
        "console" +
        (collapsed ? " collapsed" : "") +
        (menuOpen ? " menu-open" : "") +
        (panelMode ? " panel-mode" : "")
      }
    >
      <TopBar
        user={user}
        pathname={pathname}
        theme={theme}
        onToggleTheme={toggleTheme}
        onToggleMenu={toggleMenu}
        onLogout={onLogout}
        onChangePassword={onChangePassword}
        matchControl={allowedPaths.has("/match/play")}
      />
      <nav className="sidebar" aria-label="主選單">
        {menuGroups.map((group) => {
          const items = group.items.filter((item) => allowedPaths.has(item.path));
          const showDisplays = group.title === displaysMenuGroup && allowedPaths.has(displayManagementPath);
          if (items.length === 0 && !showDisplays) return null;
          return (
            <div className="nav-group" key={group.title}>
              <div className="nav-title">{group.title}</div>
              {items.map((item) => (
                <Link
                  key={item.path}
                  href={item.path}
                  className={"nav-item" + (item.path === pathname ? " current" : "")}
                  aria-current={item.path === pathname ? "page" : undefined}
                  title={item.label}
                >
                  <item.icon className="icon" aria-hidden />
                  <span>{item.label}</span>
                </Link>
              ))}
              {showDisplays && <DisplaysSubmenu pathname={pathname} />}
            </div>
          );
        })}
      </nav>
      <button className="menu-scrim" aria-label="關閉選單" onClick={() => setMenuOpen(false)} />
      <main className="content">
        <StreamDownBanner />
        {heading && (
          <div className="page-head">
            <div>
              <div className="crumb">{heading.group}</div>
              <h1>{heading.item.label}</h1>
            </div>
          </div>
        )}
        {!heading && currentRoute && !currentRoute.hidden && (
          <div className="page-head">
            <h1>{currentRoute.label}</h1>
          </div>
        )}
        {children}
      </main>
    </div>
  );
}

/** A page opening, or a reconnect that succeeds at once, should not flash the banner. */
const streamDownGraceMs = 2000;

/**
 * Says plainly, above every page, that live updates have stopped, so nobody acts
 * on a score or status that is no longer current.
 */
function StreamDownBanner() {
  const { connected } = useField();
  const [shown, setShown] = useState(false);
  useEffect(() => {
    if (connected) {
      setShown(false);
      return;
    }
    const timer = window.setTimeout(() => setShown(true), streamDownGraceMs);
    return () => window.clearTimeout(timer);
  }, [connected]);
  if (!shown) return null;
  return (
    <div className="stream-down-banner" role="alert">
      <TriangleAlert className="icon" aria-hidden />
      <span>
        <b>即時更新中斷，重新連線中</b>
        <span>畫面上的比分與狀態可能已經過時；連上後會自動更新。</span>
      </span>
    </div>
  );
}

function DisplaysSubmenu({ pathname }: { pathname: string }) {
  const [open, setOpen] = useState(pathname === displayManagementPath);
  return (
    <div className={"nav-sub" + (open ? " open" : "")}>
      <button className="nav-item" aria-expanded={open} onClick={() => setOpen(!open)} title="顯示器">
        <DisplaysIcon className="icon" aria-hidden />
        <span>顯示器</span>
        <ChevronRight className="icon chevron" aria-hidden />
      </button>
      {open && (
        <div className="sub">
          <Link
            href={displayManagementPath}
            className={"nav-item" + (pathname === displayManagementPath ? " current" : "")}
            aria-current={pathname === displayManagementPath ? "page" : undefined}
          >
            <span>管理與指派</span>
          </Link>
          {displayPreviews.map((preview) => (
            <a
              key={preview.type}
              className="nav-item"
              href={displayPreviewAddress(preview)}
              target="_blank"
              rel="noreferrer"
              title={`在新分頁預覽${preview.label}`}
            >
              <span>{preview.label}</span>
              <ExternalLink className="icon external" aria-hidden />
            </a>
          ))}
        </div>
      )}
    </div>
  );
}

interface TopBarProps {
  user: User;
  pathname: string;
  theme: "light" | "dark";
  onToggleTheme: () => void;
  onToggleMenu: () => void;
  onLogout: () => void;
  onChangePassword: () => void;
  /** Whether this person may open match control, where the match chip leads. */
  matchControl: boolean;
}

function TopBar({
  user,
  pathname,
  theme,
  onToggleTheme,
  onToggleMenu,
  onLogout,
  onChangePassword,
  matchControl,
}: TopBarProps) {
  const eventName = useEventName(pathname);
  return (
    <header className="topbar">
      <button className="icon-button" aria-label="展開或收合選單" onClick={onToggleMenu}>
        <Menu className="icon" />
      </button>
      <div className="brand">
        <Link href="/" title="首頁">
          <span className="logo" aria-hidden />
          <span className="brand-name">RallyPilot FMS</span>
        </Link>
      </div>
      <span className="event-name">{eventName}</span>
      <MatchChip linked={matchControl} />
      <WarningChip user={user} />
      <span className="top-spacer" />
      <button
        className="icon-button"
        aria-label={theme === "dark" ? "切換成淺色" : "切換成深色"}
        title={theme === "dark" ? "切換成淺色" : "切換成深色"}
        onClick={onToggleTheme}
      >
        {theme === "dark" ? <Sun className="icon" /> : <Moon className="icon" />}
      </button>
      <UserMenu user={user} onLogout={onLogout} onChangePassword={onChangePassword} />
    </header>
  );
}

/** Re-read on every page change, so a name saved in settings shows without a reload. */
function useEventName(pathname: string): string {
  const [name, setName] = useState("");
  useEffect(() => {
    apiGet<{ name: string }>("/api/v1/event")
      .then((settings) => setName(settings.name))
      .catch(() => undefined);
  }, [pathname]);
  return name;
}

const stateLabels: Record<FieldSnapshot["state"], string> = {
  idle: "未載入",
  pre_start: "待開賽",
  running: "比賽中",
  post_match: "已結束",
};

/** The match on the field; it leads to match control for those who may open it. */
function MatchChip({ linked }: { linked: boolean }) {
  const { snapshot, match, connected } = useField();
  if (!snapshot) return null;
  const label = (match?.match && matchName(match.match)) ?? (snapshot.state === "idle" ? "未載入比賽" : "測試賽");
  const content = (
    <>
      <span className={"dot " + (!connected ? "bad" : snapshot.state === "running" ? "ok" : "idle")} />
      <b>{label}</b>
      <span className="chip-state">
        {snapshot.state === "running" && snapshot.phase ? phaseLabel(snapshot.phase) : stateLabels[snapshot.state]}
      </span>
      {snapshot.state === "running" && <b>{formatSeconds(snapshot.secondsRemaining)}</b>}
    </>
  );
  return linked ? (
    <Link href="/match/play" className="top-chip" title="前往比賽控制">
      {content}
    </Link>
  ) : (
    <span className="top-chip">{content}</span>
  );
}

function formatSeconds(totalSeconds: number): string {
  const minutes = Math.floor(totalSeconds / 60);
  return `${minutes}:${String(totalSeconds % 60).padStart(2, "0")}`;
}

/** A warning and the page where it can be dealt with, when there is one. */
interface Warning {
  text: string;
  href?: string;
}

const statusPath = "/status";

/** Everything about the field that someone should look at, each with the page that handles it. */
function fieldWarningItems(snapshot: FieldSnapshot | null, connected: boolean): Warning[] {
  const warnings: Warning[] = [];
  if (!connected) warnings.push({ text: "與伺服器斷線，畫面資料可能過時。" });
  if (!snapshot) return warnings;
  if (snapshot.fieldEStop) warnings.push({ text: "場地急停已按下。", href: "/match/play" });
  if (!snapshot.noDriverStations && !snapshot.dsService.ready) {
    warnings.push({ text: `Driver Station 服務未就緒：${translate(snapshot.dsService.error)}`, href: statusPath });
  }
  if (!snapshot.noDriverStations && snapshot.dsService.warning) {
    warnings.push({ text: translate(snapshot.dsService.warning), href: statusPath });
  }
  if (snapshot.networkError) {
    warnings.push({ text: `場地網路設定失敗：${translate(snapshot.networkError)}`, href: statusPath });
  }
  if (snapshot.fieldIO?.plcEnabled && !snapshot.fieldIO.plcHealthy) warnings.push({ text: "PLC 異常。", href: statusPath });
  return warnings;
}

/** Everything about the field that someone should look at, gathered in one place. */
export function fieldWarnings(snapshot: FieldSnapshot | null, connected: boolean): string[] {
  return fieldWarningItems(snapshot, connected).map((warning) => warning.text);
}

/** Services that stopped working, beside the field warnings, so every page shows them. */
function serviceWarnings(services: ServiceStatus[] | null, networkErrorShown: boolean): Warning[] {
  return (services ?? [])
    // DS and PLC trouble is already among the field warnings.
    .filter((service) => service.level === "bad" && service.id !== "ds" && service.id !== "plc")
    .filter((service) => !(service.id === "network" && networkErrorShown))
    .map((service) => {
      const detail = translate(service.detail);
      return { text: `${serviceName(service)} ${serviceStateText(service)}${detail ? `：${detail}` : ""}`, href: statusPath };
    });
}

function WarningChip({ user }: { user: User }) {
  const { snapshot, connected } = useField();
  const { services } = useServiceStatus(watchesServices(user) ? serviceWarningPollMs : 0);
  const warnings = [...fieldWarningItems(snapshot, connected), ...serviceWarnings(services, Boolean(snapshot?.networkError))];
  // Only the field crew may open the pages the warnings point to.
  const linked = watchesServices(user);
  const [open, setOpen] = useState(false);
  const containerRef = useClickOutside<HTMLDivElement>(() => setOpen(false));
  if (warnings.length === 0) return null;
  return (
    <div className="top-popover-anchor" ref={containerRef}>
      <button className="top-chip warning-chip" aria-expanded={open} onClick={() => setOpen(!open)}>
        <TriangleAlert className="icon" aria-hidden />
        <span className="chip-state">{warnings.length === 1 ? "1 個警告" : `${warnings.length} 個警告`}</span>
      </button>
      {open && (
        <ul className="top-popover warning-list" role="list">
          {warnings.map((warning) => (
            <li key={warning.text}>
              {linked && warning.href ? (
                <Link href={warning.href} onClick={() => setOpen(false)}>
                  {warning.text} →
                </Link>
              ) : (
                warning.text
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function UserMenu({
  user,
  onLogout,
  onChangePassword,
}: {
  user: User;
  onLogout: () => void;
  onChangePassword: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [error, setError] = useState("");
  const containerRef = useClickOutside<HTMLDivElement>(() => setOpen(false));

  async function signOut() {
    try {
      await logout();
      onLogout();
    } catch {
      setError("登出失敗，請重試");
    }
  }

  return (
    <div className="top-popover-anchor" ref={containerRef}>
      <button className="top-button user-button" aria-expanded={open} onClick={() => setOpen(!open)}>
        <CircleUser className="icon" aria-hidden />
        <span>
          <b>{user.username}</b>
          <span className="user-role"> · {roleLabels[user.role]}</span>
        </span>
      </button>
      {open && (
        <div className="top-popover user-popover">
          <button
            className="menu-row"
            onClick={() => {
              setOpen(false);
              onChangePassword();
            }}
          >
            <KeyRound className="icon" aria-hidden /> 修改密碼
          </button>
          <button className="menu-row" onClick={() => void signOut()}>
            <LogOut className="icon" aria-hidden /> 登出
          </button>
          {error && (
            <p role="alert" className="error">
              {error}
            </p>
          )}
        </div>
      )}
    </div>
  );
}

function useClickOutside<Element extends HTMLElement>(onOutside: () => void) {
  const ref = useRef<Element>(null);
  const handlerRef = useRef(onOutside);
  handlerRef.current = onOutside;
  useEffect(() => {
    function handle(event: MouseEvent) {
      if (ref.current && !ref.current.contains(event.target as Node)) handlerRef.current();
    }
    document.addEventListener("mousedown", handle);
    return () => document.removeEventListener("mousedown", handle);
  }, []);
  return ref;
}
