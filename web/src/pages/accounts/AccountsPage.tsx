import { useEffect, useState, type FormEvent } from "react";
import {
  createBatch,
  createUser,
  getAuthSettings,
  getUsers,
  resetPassword,
  saveAuthSettings,
  updateUser,
  type AuthSettings,
  type BatchUsers,
  type Role,
  type User,
} from "../../api";
import type { PageProps } from "../../routes";
import { Card, ErrorText, roleLabels, useAction } from "../../ui";
import { AuditLog } from "./AuditLog";
import "./accounts.css";

const minimumPasswordLength = 8;
const maximumBatchCount = 30;
const millisecondsPerSecond = 1000;

function RoleSelect({
  value,
  onChange,
  disabled,
  title,
}: {
  value: Role;
  onChange: (role: Role) => void;
  disabled?: boolean;
  title?: string;
}) {
  return (
    <select
      aria-label="角色"
      value={value}
      disabled={disabled}
      title={title}
      onChange={(event) => onChange(event.target.value as Role)}
    >
      {(Object.keys(roleLabels) as Role[]).map((role) => (
        <option key={role} value={role}>
          {roleLabels[role]}
        </option>
      ))}
    </select>
  );
}

function Secret({ password }: { password: string }) {
  const [message, setMessage] = useState("");
  return (
    <div className="account-secret" role="status">
      <code>{password}</code>
      <button
        className="secondary small"
        onClick={() => {
          navigator.clipboard
            .writeText(password)
            .then(() => setMessage("已複製"))
            .catch(() => setMessage("無法複製，請手動選取密碼。"));
        }}
      >
        複製
      </button>
      <p>只會顯示這一次，請交給本人。</p>
      <span>{message}</span>
    </div>
  );
}

function AccountRow({ account, own, update }: { account: User; own: boolean; update: (user: User) => void }) {
  const action = useAction();
  const [resetting, setResetting] = useState(false);
  const [custom, setCustom] = useState(false);
  const [password, setPassword] = useState("");
  const [generated, setGenerated] = useState("");
  const title = own ? "不能變更自己的角色或停用自己的帳號" : undefined;
  return (
    <tr>
      <th>{account.username}</th>
      <td>
        <div className="account-role">
          <RoleSelect
            value={account.role}
            disabled={own || action.busy}
            title={title}
            onChange={(role) => {
              void action.run(async () => update(await updateUser(account.id, { role })));
            }}
          />
          {account.role === "scorer" && (
            <select
              aria-label={`${account.username} 負責的一方`}
              value={account.alliance ?? ""}
              disabled={action.busy}
              onChange={(event) => {
                const alliance = event.target.value as "" | "red" | "blue";
                void action.run(async () => update(await updateUser(account.id, { alliance })));
              }}
            >
              <option value="">紅藍皆可</option>
              <option value="red">只記紅方</option>
              <option value="blue">只記藍方</option>
            </select>
          )}
        </div>
      </td>
      <td>
        {account.disabled ? "停用" : "啟用"}{" "}
        <button
          className="secondary small"
          disabled={own || action.busy}
          title={title}
          onClick={() => {
            void action.run(async () => update(await updateUser(account.id, { disabled: !account.disabled })));
          }}
        >
          {account.disabled ? "恢復" : "停用"}
        </button>
      </td>
      <td>
        {account.lastLoginAt
          ? new Date(account.lastLoginAt * millisecondsPerSecond).toLocaleString()
          : "從未"}
      </td>
      <td>
        <button
          className="secondary small"
          onClick={() => {
            setResetting(!resetting);
            setGenerated("");
            setPassword("");
          }}
        >
          重設密碼
        </button>
        {resetting && (
          <form
            onSubmit={(event) => {
              event.preventDefault();
              void action.run(async () => {
                const result = await resetPassword(account.id, custom ? password : "");
                setGenerated(result.password);
                setPassword("");
                setResetting(false);
              });
            }}
          >
            <label>
              重設密碼
              <select
                value={custom ? "custom" : "random"}
                onChange={(event) => setCustom(event.target.value === "custom")}
              >
                <option value="random">產生隨機密碼</option>
                <option value="custom">自訂</option>
              </select>
            </label>
            {custom && (
              <input
                aria-label="自訂密碼"
                type="password"
                required
                minLength={minimumPasswordLength}
                value={password}
                onChange={(event) => setPassword(event.target.value)}
              />
            )}
            <button disabled={action.busy}>儲存</button>
            <button type="button" className="secondary" onClick={() => setResetting(false)}>
              取消
            </button>
          </form>
        )}
        {generated && <Secret password={generated} />}
        <ErrorText>{action.error}</ErrorText>
      </td>
    </tr>
  );
}

/** Manages accounts and keeps one-time passwords only in this mounted page. */
export function AccountsPage({ user }: PageProps) {
  const [users, setUsers] = useState<User[]>([]);
  const [settings, setSettings] = useState<AuthSettings>();
  const [idleMinutes, setIdleMinutes] = useState(0);
  const [username, setUsername] = useState("");
  const [role, setRole] = useState<Role>("referee");
  const [password, setPassword] = useState("");
  const [generated, setGenerated] = useState("");
  const [prefix, setPrefix] = useState("ref");
  const [from, setFrom] = useState(1);
  const [count, setCount] = useState(6);
  const [batchRole, setBatchRole] = useState<Role>("referee");
  const [batch, setBatch] = useState<BatchUsers>();
  const load = useAction();
  const create = useAction();
  const batchAction = useAction();
  const settingsAction = useAction();
  const [saved, setSaved] = useState(false);
  useEffect(() => {
    void load.run(async () => {
      const [accounts, configuration] = await Promise.all([getUsers(), getAuthSettings()]);
      setUsers(accounts.users);
      setSettings(configuration);
      setIdleMinutes(configuration.idleMinutes);
    });
  }, [load.run]);
  function addAccount(event: FormEvent) {
    event.preventDefault();
    setGenerated("");
    void create.run(async () => {
      const result = await createUser(username, role, password);
      setGenerated(result.password ?? "");
      setUsers((previous) => [...previous, result]);
      setUsername("");
      setPassword("");
    });
  }
  return (
    <div className="accounts-page split-layout">
      <div className="split-main">
        <ErrorText>{load.error}</ErrorText>
        <Card title="帳號">
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  {["帳號", "角色", "狀態", "最後登入", "重設密碼"].map((label) => (
                    <th key={label}>{label}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {users.map((account) => (
                  <AccountRow
                    key={account.id}
                    account={account}
                    own={account.id === user?.id}
                    update={(updated) =>
                      setUsers((previous) =>
                        previous.map((entry) => (entry.id === updated.id ? updated : entry)),
                      )
                    }
                  />
                ))}
              </tbody>
            </table>
          </div>
        </Card>
        <AuditLog users={users} />
      </div>
      <div className="split-side">
        <Card title="新增帳號">
          <form onSubmit={addAccount}>
            <div className="account-fields">
              <label>
                帳號名稱
                <input required value={username} onChange={(event) => setUsername(event.target.value)} />
              </label>
              <label>
                角色
                <RoleSelect value={role} onChange={setRole} />
              </label>
              <label>
                密碼
                <input
                  type="password"
                  placeholder="留空自動產生"
                  minLength={minimumPasswordLength}
                  value={password}
                  onChange={(event) => setPassword(event.target.value)}
                />
              </label>
            </div>
            <ErrorText>{create.error}</ErrorText>
            <button disabled={create.busy}>新增帳號</button>
          </form>
          {generated && <Secret password={generated} />}
        </Card>
        <Card title="批次建立">
          <form
            onSubmit={(event) => {
              event.preventDefault();
              setBatch(undefined);
              void batchAction.run(async () => {
                const result = await createBatch(prefix, from, count, batchRole);
                setBatch(result);
                setUsers((await getUsers()).users);
              });
            }}
          >
            <div className="account-fields">
              <label>
                前綴
                <input required value={prefix} onChange={(event) => setPrefix(event.target.value)} />
              </label>
              <label>
                起始編號
                <input
                  type="number"
                  required
                  min={0}
                  value={from}
                  onChange={(event) => setFrom(Number(event.target.value))}
                />
              </label>
              <label>
                數量
                <input
                  type="number"
                  required
                  min={1}
                  max={maximumBatchCount}
                  value={count}
                  onChange={(event) => setCount(Number(event.target.value))}
                />
              </label>
              <label>
                角色
                <RoleSelect value={batchRole} onChange={setBatchRole} />
              </label>
            </div>
            <ErrorText>{batchAction.error}</ErrorText>
            <button disabled={batchAction.busy}>批次建立</button>
          </form>
          <p className="muted">密碼只會顯示於此結果，離開頁面後即消失，請立即列印交給本人。</p>
          {batch && (
            <>
              <button className="secondary" onClick={() => window.print()}>
                列印
              </button>
              <div className="account-sheet">
                <h2>帳號清單</h2>
                <div className="table-wrap">
                  <table>
                    <thead>
                      <tr>
                        <th>帳號</th>
                        <th>角色</th>
                        <th>密碼</th>
                      </tr>
                    </thead>
                    <tbody>
                      {batch.created.map((account) => (
                        <tr key={account.id}>
                          <td>{account.username}</td>
                          <td>{roleLabels[account.role]}</td>
                          <td>{account.password}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
                {batch.skipped.length > 0 && <p>已略過：{batch.skipped.join("、")}</p>}
              </div>
            </>
          )}
        </Card>
        {settings && (
          <Card title="登入設定">
            <form
              onSubmit={(event) => {
                event.preventDefault();
                setSaved(false);
                void settingsAction.run(async () => {
                  const result = await saveAuthSettings(idleMinutes);
                  setSettings(result);
                  setIdleMinutes(result.idleMinutes);
                  setSaved(true);
                });
              }}
            >
              <label>
                閒置登出時間（分鐘）
                <input
                  type="number"
                  required
                  min={settings.minIdleMinutes}
                  max={settings.maxIdleMinutes}
                  value={idleMinutes}
                  onChange={(event) => setIdleMinutes(Number(event.target.value))}
                />
              </label>
              <p className="muted">有操作就會延長；登入後最長 {settings.maxHours} 小時一定要重新登入。</p>
              <ErrorText>{settingsAction.error}</ErrorText>
              {saved && <p role="status">已儲存</p>}
              <button disabled={settingsAction.busy}>儲存</button>
            </form>
          </Card>
        )}
      </div>
    </div>
  );
}
