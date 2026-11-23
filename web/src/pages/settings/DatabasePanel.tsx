import { useEffect, useState, type FormEvent } from "react";
import { ApiError, apiGet, apiSend } from "../../api";
import { Card, ErrorText, useAction } from "../../ui";
import { problemMessage } from "../../messages";

type Level = "practice" | "qualification" | "playoff";

const levelLabels: Record<Level, string> = {
  practice: "練習賽",
  qualification: "資格賽",
  playoff: "聯盟賽",
};

const levelNotes: Record<Level, string> = {
  practice: "刪除練習賽的賽程、成績和預排休息。",
  qualification: "刪除資格賽的賽程、成績、預排休息和排名。",
  playoff: "刪除聯盟賽的賽程、成績、預排休息、聯盟、聯盟選擇和對戰表。",
};

/** What the server asks an admin to type: the event name, else its key. */
function confirmationText(event: { name: string; eventKey: string }): string {
  return event.name.trim() || event.eventKey || "CONFIRM";
}

/** Sends a backup file as the request body, which apiSend cannot do. */
async function uploadBackup(file: File, confirm: string): Promise<void> {
  const response = await fetch(`/api/v1/database/restore?confirm=${encodeURIComponent(confirm)}`, {
    method: "POST",
    headers: { "Content-Type": "application/octet-stream" },
    body: file,
  });
  if (!response.ok) {
    const problem = await response.json().catch(() => null);
    throw new ApiError(response.status, problemMessage(problem, `還原失敗（${response.status}）`));
  }
}

/** Backup, restore and per-level clear, after Cheesy Arena's database settings. Admins only. */
export function DatabasePanel() {
  const [expected, setExpected] = useState("");
  const [action, setAction] = useState<"restore" | Level | "">("");
  const [file, setFile] = useState<File | null>(null);
  const [typed, setTyped] = useState("");
  const [done, setDone] = useState("");
  const { error, busy, run } = useAction();

  useEffect(() => {
    apiGet<{ name: string; eventKey: string }>("/api/v1/event")
      .then((event) => setExpected(confirmationText(event)))
      .catch(() => undefined);
  }, []);

  function choose(next: typeof action) {
    setAction(next);
    setTyped("");
    setFile(null);
    setDone("");
  }

  function submit(event: FormEvent) {
    event.preventDefault();
    if (action === "restore") {
      if (!file) return;
      void run(async () => {
        await uploadBackup(file, typed);
        // Every session ends with a restore, so the sign-in page comes next.
        window.location.reload();
      });
    } else if (action) {
      void run(async () => {
        await apiSend("POST", "/api/v1/database/clear", { level: action, confirm: typed });
        setDone(`已清除${levelLabels[action]}。清除前的資料已備份到 backups\\before-changes。`);
        setAction("");
        setTyped("");
      });
    }
  }

  return (
    <Card title="資料庫">
      <p>下載完整的資料庫副本，可用來還原整場活動。副本含密碼雜湊與 WPA 金鑰，必須妥善保管。</p>
      <p className="muted">每次升級前，系統也會自動備份到資料夾 backups\upgrades。</p>
      <div className="actions">
        <a className="button-link" href="/api/v1/backup" download>
          下載資料庫備份
        </a>
        <button type="button" className="secondary" onClick={() => choose("restore")}>
          從備份還原
        </button>
      </div>
      <div className="actions">
        {(Object.keys(levelLabels) as Level[]).map((level) => (
          <button key={level} type="button" className="secondary" onClick={() => choose(level)}>
            清除{levelLabels[level]}資料
          </button>
        ))}
      </div>
      {done && <p className="badge ok">{done}</p>}
      {action && (
        <form className="database-confirm" onSubmit={submit}>
          <strong>{action === "restore" ? "從備份還原" : `清除${levelLabels[action]}資料`}</strong>
          <p>
            {action === "restore"
              ? "用備份檔取代目前所有資料，包括帳號。還原後所有人都要重新登入。"
              : levelNotes[action]}
            場上載入的比賽會先卸下；比賽進行中或有成績待公布時不能執行。執行前會自動備份目前的資料到 backups\before-changes。
          </p>
          {action === "restore" && (
            <label>
              備份檔（.db）
              <input type="file" accept=".db" required onChange={(event) => setFile(event.target.files?.[0] ?? null)} />
            </label>
          )}
          <label>
            輸入活動名稱「{expected}」以確認
            <input value={typed} autoComplete="off" onChange={(event) => setTyped(event.target.value)} />
          </label>
          <ErrorText>{error}</ErrorText>
          <div className="actions">
            <button className="danger" disabled={busy || typed.trim() !== expected || (action === "restore" && !file)}>
              {action === "restore" ? "還原" : "清除"}
            </button>
            <button type="button" className="secondary" onClick={() => choose("")}>
              取消
            </button>
          </div>
        </form>
      )}
    </Card>
  );
}
