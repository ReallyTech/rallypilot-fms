import { useEffect, useState, type FormEvent } from "react";
import { Card, ErrorText, useAction } from "../../ui";
import { displayTypes, type ManagedDisplay } from "../../displays/ManagedScreen";
import "./supervision.css";
interface Connection {
  token: string;
  id: string;
  code: string;
  ip: string;
  width: number;
  height: number;
  online: boolean;
  lastSeen: string;
  config: ManagedDisplay;
}
async function request(path: string, method = "GET", body?: unknown) {
  const response = await fetch(`/api/v1/displays${path}`, {
    method,
    headers: { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!response.ok) {
    const problem = await response.json();
    throw new Error(problem.detail || "操作失敗");
  }
  return response.status === 204 ? null : response.json();
}
function displayURL(display: ManagedDisplay) {
  const query = new URLSearchParams(display.params);
  query.set("id", display.id);
  query.set("type", display.type);
  return `${location.origin}/display?${query}`;
}
export function Supervision() {
  const [data, setData] = useState<{ displays: ManagedDisplay[]; groups: Record<string, Connection[]> }>({
    displays: [],
    groups: {},
  });
  const [error, setError] = useState("");
  const action = useAction();
  const refresh = () =>
    request("")
      .then(setData)
      .catch((failure) => setError(String(failure)));
  useEffect(() => {
    refresh();
    const timer = setInterval(refresh, 3000);
    return () => clearInterval(timer);
  }, []);
  const run = (operation: () => Promise<unknown>) =>
    action.run(async () => {
      try {
        await operation();
        setError("");
        await refresh();
      } catch (failure) {
        setError(String(failure));
      }
    });
  return (
    <div className="display-supervision">
      <h2>顯示器監看</h2>
      <p>瀏覽器當機時，無法從此頁修復；請在裝置上重新啟動瀏覽器。</p>
      <p>
        <a href="/match/play">前往比賽頁面設定觀眾畫面</a> ·{" "}
        <a href="/display" target="_blank">
          開啟配對畫面
        </a>
      </p>
      <ErrorText>{error || action.error}</ErrorText>
      <Card title="新增顯示器">
        <Editor onSave={(display) => run(() => request("", "POST", display))} />
      </Card>
      {Object.entries(data.groups).map(([ip, connections]) => (
        <Card key={ip} title={`裝置 ${ip}`}>
          {connections.map((connection) => (
            <div className="connection-row" key={connection.token}>
              <strong>{connection.id || connection.code || "暫時顯示器"}</strong>
              <span>
                {connection.online
                  ? "上線"
                  : `離線 ${Math.floor((Date.now() - Date.parse(connection.lastSeen)) / 1000)} 秒`}{" "}
                · {connection.width} × {connection.height}
              </span>
              {connection.online && !connection.id && (
                <Editor
                  initial={{ ...connection.config, id: "", label: "" }}
                  onSave={(display) =>
                    run(() =>
                      request(connection.config.type ? "/adopt" : "/assign", "POST", {
                        token: connection.token,
                        display,
                      }),
                    )
                  }
                  submitLabel={connection.config.type ? "收編" : "指派"}
                />
              )}
            </div>
          ))}
        </Card>
      ))}
      {data.displays.map((display) => {
        const live = Object.values(data.groups)
          .flat()
          .filter((connection) => connection.id === display.id && connection.online);
        return (
          <Card
            key={display.id}
            title={`${display.label || display.id} · ${live.length ? "上線" : "離線"} · ${live.length} 個連線${live.length > 1 ? "（鏡像／重複連線）" : ""}`}
          >
            <Editor initial={display} onSave={(next) => run(() => request(`/${display.id}`, "PUT", next))} />
            <div className="display-actions">
              <button onClick={() => run(() => request(`/${display.id}/reload`, "POST"))}>重新載入</button>
              <button onClick={() => run(() => request(`/${display.id}/identify`, "POST"))}>辨識 10 秒</button>
              <button onClick={() => run(() => navigator.clipboard.writeText(displayURL(display)))}>複製網址</button>
              <button onClick={() => run(() => request(`/${display.id}`, "DELETE"))}>刪除</button>
            </div>
          </Card>
        );
      })}
    </div>
  );
}
function Editor({
  initial,
  onSave,
  submitLabel = "儲存",
}: {
  initial?: ManagedDisplay;
  onSave: (display: ManagedDisplay) => void;
  submitLabel?: string;
}) {
  const [display, setDisplay] = useState<ManagedDisplay>(
    initial ?? { id: "", label: "", type: "audience", params: {} },
  );
  const parameter = (name: string, value: string) =>
    setDisplay({ ...display, params: { ...display.params, [name]: value } });
  function submit(event: FormEvent) {
    event.preventDefault();
    onSave(display);
  }
  return (
    <form className="display-editor" onSubmit={submit}>
      <label>
        名稱 ID
        <input
          required
          pattern="[a-z][a-z0-9-]{0,47}"
          value={display.id}
          disabled={Boolean(initial?.id)}
          onChange={(event) => setDisplay({ ...display, id: event.target.value })}
        />
      </label>
      <label>
        標籤
        <input
          maxLength={100}
          value={display.label}
          onChange={(event) => setDisplay({ ...display, label: event.target.value })}
        />
      </label>
      <label>
        類型
        <select
          value={display.type || "audience"}
          onChange={(event) => setDisplay({ ...display, type: event.target.value })}
        >
          {displayTypes.map((type) => (
            <option key={type}>{type}</option>
          ))}
        </select>
      </label>
      <label>
        背景
        <input
          type="color"
          value={`#${display.params.background || (["audience", "wall", "lower_third"].includes(display.type) ? "00ff00" : "101827")}`}
          onChange={(event) => parameter("background", event.target.value.slice(1))}
        />
      </label>
      <label>
        <input
          type="checkbox"
          checked={display.params.reversed === "1"}
          onChange={(event) => parameter("reversed", event.target.checked ? "1" : "0")}
        />
        交換紅藍
      </label>
      {display.type === "audience" && (
        <label>
          <input
            type="checkbox"
            checked={display.params.sound === "1"}
            onChange={(event) => parameter("sound", event.target.checked ? "1" : "0")}
          />
          音效
        </label>
      )}
      {display.type === "station" && (
        <label>
          站位
          <select value={display.params.station || "R1"} onChange={(event) => parameter("station", event.target.value)}>
            {["R1", "R2", "R3", "B1", "B2", "B3"].map((station) => (
              <option key={station}>{station}</option>
            ))}
          </select>
        </label>
      )}
      {display.type === "sponsors" && (
        <label>
          輪播秒數
          <input
            type="number"
            min={1}
            max={3600}
            value={display.params.seconds || 10}
            onChange={(event) => parameter("seconds", event.target.value)}
          />
        </label>
      )}
      <button>{submitLabel}</button>
    </form>
  );
}
