import { useEffect, useState, type FormEvent } from "react";
import {
  ApiError,
  getHealth,
  getMe,
  login,
  logout,
  getSetup,
  setupAdmin,
  onUnauthorized,
  changePassword,
  type SetupStatus,
  type Health,
  type User,
} from "./api";
import { ManagedScreen } from "./displays/ManagedScreen";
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
import { Link, navigate, usePathname } from "./router";
import { ErrorText, can, roleLabels } from "./ui";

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

const homePath = routes[0].path;

export function App() {
  const pathname = usePathname();
  return (
    <FieldStreamProvider>
      {pathname.startsWith("/print/") ? (
        <PrintPage />
      ) : pathname === "/display" ? (
        <Display />
      ) : (
        <Console pathname={pathname} />
      )}
    </FieldStreamProvider>
  );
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
    if (pathname === "/") {
      navigate(homePath, { replace: true });
    }
  }, [pathname]);

  useEffect(() => {
    if (!user) return;
    onUnauthorized(() => {
      setLoadError("登入已逾時或帳號已變更，請重新登入。");
      setUser(null);
    });
    return () => onUnauthorized();
  }, [user]);

  const visible = routes.filter((route) => route.roles.length === 0 || can(user, ...route.roles));
  const route = visible.find((candidate) => candidate.path === pathname);

  return (
    <main className="shell">
      <header className="top">
        <h1>RallyPilot FMS</h1>
        <span className="version">{health ? `版本 ${health.version}` : "伺服器離線"}</span>
        {user && <Session user={user} onLogout={() => setUser(null)} />}
      </header>
      {!loading &&
        !user &&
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
      {user && (
        <>
          <nav className="tabs" aria-label="主選單">
            {visible
              .filter((item) => !item.hidden)
              .map((item) => (
                <Link
                  key={item.path}
                  href={item.path}
                  className={item === route ? "tab current" : "tab"}
                  aria-current={item === route ? "page" : undefined}
                >
                  {item.label}
                </Link>
              ))}
          </nav>
          {route ? (
            <route.page user={user} />
          ) : (
            pathname !== "/" && <p className="muted">找不到這個頁面，或你沒有權限。</p>
          )}
        </>
      )}
    </main>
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

function Session({ user, onLogout }: { user: User; onLogout: () => void }) {
  const [error, setError] = useState("");
  const [changing, setChanging] = useState(false);

  async function signOut() {
    try {
      await logout();
      onLogout();
    } catch {
      setError("登出失敗，請重試");
    }
  }

  return (
    <div className="session">
      <span>
        {user.username}（{roleLabels[user.role]}）
      </span>
      {error && (
        <span role="alert" className="error">
          {error}
        </span>
      )}
      <button className="secondary small" onClick={() => setChanging(true)}>
        修改密碼
      </button>
      {changing && <PasswordForm onClose={() => setChanging(false)} />}
      <button className="secondary" onClick={signOut}>
        登出
      </button>
    </div>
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
