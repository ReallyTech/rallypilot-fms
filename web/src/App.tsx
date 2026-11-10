import { useEffect, useState, type FormEvent } from "react";
import { ApiError, getHealth, getMe, login, logout, type Health, type User } from "./api";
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
  ...publishingRoutes,
  ...reportRoutes,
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
  const [loadError, setLoadError] = useState("");

  useEffect(() => {
    getHealth()
      .then(setHealth)
      .catch(() => setHealth(null));
    getMe()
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

  const visible = routes.filter((route) => route.roles.length === 0 || can(user, ...route.roles));
  const route = visible.find((candidate) => candidate.path === pathname);

  return (
    <main className="shell">
      <header className="top">
        <h1>RallyPilot FMS</h1>
        <span className="version">{health ? `版本 ${health.version}` : "伺服器離線"}</span>
        {user && <Session user={user} onLogout={() => setUser(null)} />}
      </header>
      {!loading && !user && <LoginForm initialError={loadError} onLogin={setUser} />}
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
      <button className="secondary" onClick={signOut}>
        登出
      </button>
    </div>
  );
}
