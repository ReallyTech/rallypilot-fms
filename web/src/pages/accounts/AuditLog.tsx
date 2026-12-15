import { useEffect, useState } from "react";
import { auditUrl, getAudit, type AuditEntry, type User } from "../../api";
import { Card, ErrorText } from "../../ui";
import { auditLabel } from "./auditLabels";

const pageSize = 100;
const millisecondsPerSecond = 1000;

/** Filters and paginates the administrative audit trail. */
export function AuditLog({ users }: { users: User[] }) {
  const [actor, setActor] = useState("");
  const [action, setAction] = useState("");
  const [entries, setEntries] = useState<AuditEntry[]>([]);
  const [more, setMore] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    let active = true;
    setBusy(true);
    setEntries([]);
    setError("");
    getAudit(actor, action)
      .then((result) => {
        if (active) {
          setEntries(result.entries);
          setMore(result.entries.length === pageSize);
        }
      })
      .catch((failure: Error) => {
        if (active) setError(failure.message);
      })
      .finally(() => {
        if (active) setBusy(false);
      });
    return () => {
      active = false;
    };
  }, [actor, action]);
  async function loadMore() {
    setBusy(true);
    setError("");
    try {
      const result = await getAudit(actor, action, entries[entries.length - 1]?.id);
      setEntries((previous) => [...previous, ...result.entries]);
      setMore(result.entries.length === pageSize);
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "無法載入記錄");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card title="稽核記錄">
      <div className="account-fields">
        <label>
          帳號
          <select value={actor} onChange={(event) => setActor(event.target.value)}>
            <option value="">全部</option>
            {users.map((user) => (
              <option key={user.id}>{user.username}</option>
            ))}
          </select>
        </label>
        <label>
          動作
          <input value={action} placeholder="match." onChange={(event) => setAction(event.target.value)} />
        </label>
      </div>
      <ErrorText>{error}</ErrorText>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              {["時間", "帳號", "動作", "說明", "位址"].map((label) => (
                <th key={label}>{label}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {entries.map((entry) => (
              <tr key={entry.id}>
                <td>{new Date(entry.at * millisecondsPerSecond).toLocaleString()}</td>
                <td>{entry.actor}</td>
                <td title={entry.action}>{auditLabel(entry.action)}</td>
                <td>{entry.detail}</td>
                <td>{entry.remoteAddr}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {more && (
        <button className="secondary" disabled={busy} onClick={() => void loadMore()}>
          載入更多
        </button>
      )}
      <a href={auditUrl(actor, action, undefined, true)} download>
        下載 CSV
      </a>
    </Card>
  );
}
