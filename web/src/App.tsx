import { useEffect, useState, type FormEvent } from "react";
import { ApiError, getHealth, getMe, login, logout, type Health, type Role, type User } from "./api";
import { FieldPanel } from "./FieldPanel";

const roleLabels: Record<Role, string> = {
  admin: "管理員",
  fta: "FTA",
  scorekeeper: "計分員",
  head_ref: "主裁判",
  referee: "裁判",
};

export function App() {
  const [user, setUser] = useState<User | null>(null);
  const [health, setHealth] = useState<Health | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");

  useEffect(() => {
    getHealth().then(setHealth).catch(() => setHealth(null));
    getMe()
      .then(setUser)
      .catch((error: unknown) => {
        if (!(error instanceof ApiError && error.status === 401)) {
          setLoadError("無法連線到伺服器");
        }
      })
      .finally(() => setLoading(false));
  }, []);

  return (
    <main className="shell">
      <header className="top">
        <h1>RallyPilot FMS</h1>
        <span className="version">{health ? `版本 ${health.version}` : "伺服器離線"}</span>
        {user && <Session user={user} onLogout={() => setUser(null)} />}
      </header>
      <FieldPanel user={user} />
      {!loading && !user && <LoginForm initialError={loadError} onLogin={setUser} />}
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
        <input value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="username" required />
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
      {error && <p role="alert" className="error">{error}</p>}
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
      <span>{user.username}（{roleLabels[user.role]}）</span>
      {error && <span role="alert" className="error">{error}</span>}
      <button className="secondary" onClick={signOut}>登出</button>
    </div>
  );
}
