import { useEffect, useRef, useState, type FormEvent } from "react";
import {
  ApiError,
  getHealth,
  getMe,
  login,
  getSetup,
  setupAdmin,
  onUnauthorized,
  changePassword,
  type SetupStatus,
  type Health,
  type User,
} from "./api";
import { ManagedScreen } from "./displays/ManagedScreen";
import { PreviewScreen } from "./displays/PreviewScreen";
import { DisplayTopicsProvider } from "./displays/topics";
import { HomePage } from "./shell/HomePage";
import { Shell } from "./shell/Shell";
import { FieldStreamProvider } from "./field";
import { allianceRoutes } from "./pages/alliance/routes";
import { displayRoutes } from "./pages/displays/routes";
import { eventRoutes } from "./pages/event/routes";
import { matchRoutes } from "./pages/match/routes";
import { refereeRoutes } from "./pages/referee/routes";
import type { Route } from "./routes";
import { deviceRoutes } from "./pages/devices/routes";
import { publishingRoutes } from "./pages/publishing/routes";
import { reportRoutes } from "./pages/reports/routes";
import { accountRoutes } from "./pages/accounts/routes";
import { matchLogRoutes } from "./pages/matchlogs/routes";
import { PrintPage } from "./print/PrintPage";
import { usePathname, navigate } from "./router";
import { ConfirmHost, ErrorText, can } from "./ui";

/** Every operator page, grouped by the area that owns it. */
const routes: Route[] = [
  ...matchRoutes,
  ...refereeRoutes,
  ...eventRoutes,
  ...allianceRoutes,
  ...displayRoutes,
  ...deviceRoutes,
  ...matchLogRoutes,
  ...publishingRoutes,
  ...reportRoutes,
  ...accountRoutes,
];

/** The home page, reached from the logo. */
const homePath = "/";

/** An address people type to sign in; the sign-in form shows on any page. */
const loginPath = "/login";

/**
 * Where each role starts after signing in, so a referee or scorer lands on their
 * own tablet. An administrator, and a scorer not bound to a side, start at home.
 */
function landingPath(user: User): string | null {
  switch (user.role) {
    case "referee":
      return "/referee/fouls";
    case "head_ref":
      return "/referee/head";
    case "scorer":
      return user.alliance ? `/referee/scoring/${user.alliance}` : null;
    case "scorekeeper":
      return "/match/play";
    case "fta":
      return "/match/monitor";
    default:
      return null;
  }
}

/** Whether a role may see a page; a scorer bound to one side does not see the other side's. */
function mayOpen(user: User | null, route: Route): boolean {
  if (route.roles.length > 0 && !can(user, ...route.roles)) return false;
  return !(route.alliance && user?.role === "scorer" && user.alliance && user.alliance !== route.alliance);
}

export function App() {
  const pathname = usePathname();
  if (pathname === "/display" || pathname === "/display/preview") {
    return (
      <DisplayTopicsProvider>
        {pathname === "/display" ? <Display /> : <PreviewScreen params={new URLSearchParams(location.search)} />}
      </DisplayTopicsProvider>
    );
  }
  if (pathname.startsWith("/print/")) {
    return (
      <FieldStreamProvider>
        <PrintPage />
      </FieldStreamProvider>
    );
  }
  return <Console pathname={pathname} />;
}

/** Displays need no login: they are read-only and show only public data. */
function Display() {
  return <ManagedScreen params={new URLSearchParams(location.search)} />;
}

function Console({ pathname }: { pathname: string }) {
  const [user, setUser] = useState<User | null>(null);
  const [health, setHealth] = useState<Health | null>(null);
  const [loading, setLoading] = useState(true);
  const [setup, setSetup] = useState<SetupStatus | null>(null);
  const [loadError, setLoadError] = useState("");
  const [changingPassword, setChangingPassword] = useState(false);

  useEffect(() => {
    getHealth()
      .then(setHealth)
      .catch(() => setHealth(null));
    getSetup()
      .then((status) => {
        setSetup(status);
        return status.needed ? null : getMe();
      })
      .then(setUser)
      .catch((error: unknown) => {
        if (!(error instanceof ApiError && error.status === 401)) {
          setLoadError("無法連線到伺服器");
        }
      })
      .finally(() => setLoading(false));
  }, []);

  useEffect(() => {
    if (!user) return;
    onUnauthorized(() => {
      setLoadError("登入已逾時或帳號已變更，請重新登入。");
      setUser(null);
    });
    return () => onUnauthorized();
  }, [user]);

  // Signing in at home sends the person to their own page, once; the logo still leads home.
  const landed = useRef(false);
  useEffect(() => {
    if (!user) {
      landed.current = false;
      return;
    }
    if (landed.current) return;
    landed.current = true;
    // Signing in at /login, which is no page of its own, also lands on the role's page.
    const fromStart = location.pathname === homePath || location.pathname === loginPath;
    if (fromStart) navigate(landingPath(user) ?? homePath, { replace: true });
  }, [user]);

  const visible = routes.filter((route) => mayOpen(user, route));
  const route = visible.find((candidate) => candidate.path === pathname);

  if (!user) {
    return (
      <main className="sign-in">
        <div className="brand-line">
          <span className="logo" aria-hidden />
          RallyPilot FMS
        </div>
        <span className="muted">{health ? `版本 ${health.version}` : loading ? "" : "伺服器離線"}</span>
        {!loading &&
          (setup?.needed ? (
            <SetupForm
              status={setup}
              onLogin={(account) => {
                setSetup({ needed: false, local: true });
                setUser(account);
              }}
            />
          ) : (
            <LoginForm key={loadError} initialError={loadError} onLogin={setUser} />
          ))}
      </main>
    );
  }

  // A WebSocket keeps the login it was opened with, so each account gets its
  // own field stream: signing in shows the score under review, signing out stops it.
  return (
    <FieldStreamProvider key={user.id}>
      <Shell
        user={user}
        pathname={pathname}
        routes={visible}
        onLogout={() => setUser(null)}
        onChangePassword={() => setChangingPassword(true)}
      >
        <ConfirmHost />
        {changingPassword && (
          <div className="modal-backdrop">
            <PasswordForm onClose={() => setChangingPassword(false)} />
          </div>
        )}
        {pathname === homePath ? (
          <HomePage user={user} routes={visible} />
        ) : route ? (
          <route.page user={user} />
        ) : (
          <p className="muted">找不到這個頁面，或你沒有權限。</p>
        )}
      </Shell>
    </FieldStreamProvider>
  );
}

function LoginForm({ initialError, onLogin }: { initialError: string; onLogin: (user: User) => void }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState(initialError);
  const [submitting, setSubmitting] = useState(false);

  async function submit(event: FormEvent) {
    event.preventDefault();
    setSubmitting(true);
    setError("");
    try {
      onLogin(await login(username, password));
    } catch (failure) {
      setError(failure instanceof ApiError ? failure.message : "無法連線到伺服器");
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <form className="card login" onSubmit={submit}>
      <h2>登入</h2>
      <label>
        帳號
        <input
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          autoComplete="username"
          required
        />
      </label>
      <label>
        密碼
        <input
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="current-password"
          required
        />
      </label>
      <ErrorText>{error}</ErrorText>
      <button disabled={submitting}>{submitting ? "登入中" : "登入"}</button>
    </form>
  );
}

const minimumPasswordLength = 8;
const successDelayMs = 1800;

function SetupForm({ status, onLogin }: { status: SetupStatus; onLogin: (user: User) => void }) {
  if (!status.local) {
    return (
      <section className="card">
        <h2>首次設定</h2>
        <p>
          尚未設定管理員。請在 FMS 主機的瀏覽器開啟 http://localhost{location.port ? ":" + location.port : ""}{" "}
          完成設定。忘記密碼時，在主機上執行 rallypilot -reset-admin。
        </p>
      </section>
    );
  }
  return <PasswordForm setup onLogin={onLogin} />;
}

function PasswordForm({
  setup = false,
  onLogin,
  onClose,
}: {
  setup?: boolean;
  onLogin?: (user: User) => void;
  onClose?: () => void;
}) {
  const [current, setCurrent] = useState("");
  const [replacement, setReplacement] = useState("");
  const [repeat, setRepeat] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [success, setSuccess] = useState(false);
  useEffect(() => {
    if (!success || !onClose) return;
    const timeout = window.setTimeout(onClose, successDelayMs);
    return () => window.clearTimeout(timeout);
  }, [success, onClose]);
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (replacement.length < minimumPasswordLength || replacement !== repeat) {
      setError("密碼至少 8 個字元，且兩次輸入必須相同。");
      return;
    }
    setBusy(true);
    setError("");
    try {
      if (setup) onLogin?.(await setupAdmin(replacement));
      else {
        await changePassword(current, replacement);
        setSuccess(true);
      }
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "無法連線到伺服器");
    } finally {
      setBusy(false);
    }
  }
  return (
    <form className="card login" onSubmit={submit}>
      <h2>{setup ? "首次設定" : "修改密碼"}</h2>
      {setup && <p>建立管理員帳號 admin，密碼至少 8 個字元。</p>}
      {!setup && (
        <label>
          目前密碼
          <input
            type="password"
            autoComplete="current-password"
            required
            value={current}
            onChange={(event) => setCurrent(event.target.value)}
          />
        </label>
      )}
      <label>
        {setup ? "密碼" : "新密碼"}
        <input
          type="password"
          autoComplete="new-password"
          required
          minLength={minimumPasswordLength}
          value={replacement}
          onChange={(event) => setReplacement(event.target.value)}
        />
      </label>
      <label>
        再輸入一次
        <input
          type="password"
          autoComplete="new-password"
          required
          minLength={minimumPasswordLength}
          value={repeat}
          onChange={(event) => setRepeat(event.target.value)}
        />
      </label>
      <ErrorText>{error}</ErrorText>
      {success && <p role="status">密碼已更新，其他裝置上的登入已登出。</p>}
      <button disabled={busy || success}>儲存</button>
      {onClose && (
        <button type="button" className="secondary" onClick={onClose}>
          取消
        </button>
      )}
    </form>
  );
}
