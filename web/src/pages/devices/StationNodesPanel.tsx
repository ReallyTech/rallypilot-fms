import { useEffect, useState, type ReactNode } from "react";
import { apiSend, getStationNodes, type StationNodes, type StationNode } from "../../api";
import { askConfirm, Card, ErrorText, formatTimestamp, stationNames, useAction } from "../../ui";

export function StationNodesPanel() {
  const [data, setData] = useState<StationNodes>({ nodes: [], pending: [] });
  const [failure, setFailure] = useState("");
  useEffect(() => {
    let active = true;
    let timer: number | undefined;
    async function poll() {
      try {
        const result = await getStationNodes();
        if (active) {
          setData(result);
          setFailure("");
        }
      } catch (error) {
        if (active) setFailure(error instanceof Error ? error.message : "無法載入站位節點");
      } finally {
        if (active) timer = window.setTimeout(poll, 2000);
      }
    }
    void poll();
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, []);
  const refresh = async () => setData(await getStationNodes());
  return (
    <Card title="站位節點">
      <ErrorText>{failure}</ErrorText>
      <h3>等待配對</h3>
      {data.pending.length === 0 ? (
        <p className="muted">沒有等待配對的節點。節點開機後會在螢幕上顯示四碼配對碼。</p>
      ) : (
        <div className="node-list">
          {data.pending.map((pending) => (
            <NodeEditor
              key={pending.code}
              code={pending.code}
              summary={
                <>
                  <span className="node-code">{pending.code}</span>
                  <span className="muted">
                    {pending.ip} · 連線於 {formatTimestamp(pending.connectedAt)}
                  </span>
                </>
              }
              refresh={refresh}
            />
          ))}
        </div>
      )}
      <h3>已配對</h3>
      {data.nodes.length === 0 ? (
        <p className="muted">尚未配對任何節點</p>
      ) : (
        <div className="node-list">
          {data.nodes.map((node) => (
            <NodeEditor key={node.id} node={node} summary={<PairedSummary node={node} />} refresh={refresh} />
          ))}
        </div>
      )}
    </Card>
  );
}

/** One line naming a paired node, whether it is online, and what it last reported. */
function PairedSummary({ node }: { node: StationNode }) {
  const details = [node.ip, `最後回報 ${formatTimestamp(node.lastSeen, "從未")}`, node.lastReport?.software]
    .filter(Boolean)
    .join(" · ");
  return (
    <>
      <span>
        <span className={`device-dot ${node.online ? "good" : "bad"}`} />
        <strong>{node.station}</strong>
        {node.label && ` · ${node.label}`} · {node.online ? "線上" : "離線"}
      </span>
      <span className="muted">{details}</span>
    </>
  );
}

/** What the node's button box last said: whether its Pico answers and each stop button's state and press count. */
function ButtonsLine({ buttons }: { buttons: NonNullable<StationNode["lastReport"]>["buttons"] }) {
  return (
    <p className="muted">
      按鈕盒 {buttons.connected ? "已連線" : "未連線"} · E-stop {buttons.eStopPressed ? "按下" : "放開"}（按過{" "}
      {buttons.eStopPresses} 次）· A-stop {buttons.aStopPressed ? "按下" : "放開"}（按過 {buttons.aStopPresses} 次）
    </p>
  );
}

function NodeEditor({
  node,
  code,
  summary,
  refresh,
}: {
  node?: StationNode;
  code?: string;
  summary: ReactNode;
  refresh: () => Promise<void>;
}) {
  const [station, setStation] = useState(node?.station || "R1");
  const [label, setLabel] = useState(node?.label || "");
  const action = useAction();
  const path = `/api/v1/station-nodes/${encodeURIComponent(node?.id ?? "")}`;
  const unchanged = node !== undefined && station === node.station && label === node.label;
  return (
    <section className="node-row">
      <p className="device-switches">{summary}</p>
      {node?.lastReport && <ButtonsLine buttons={node.lastReport.buttons} />}
      <div className="node-controls">
        <label>
          站位
          <select value={station} onChange={(event) => setStation(event.target.value)}>
            {stationNames.map((name) => (
              <option key={name}>{name}</option>
            ))}
          </select>
        </label>
        <label>
          標籤
          <input
            value={label}
            placeholder="例如：紅 1 按鈕盒"
            onChange={(event) => setLabel(event.target.value)}
          />
        </label>
        <button
          type="button"
          disabled={action.busy || unchanged}
          onClick={() =>
            void action.run(async () => {
              await apiSend(node ? "PUT" : "POST", node ? path : "/api/v1/station-nodes/assign", {
                code,
                station,
                label,
              });
              await refresh();
            })
          }
        >
          {node ? "儲存變更" : "配對"}
        </button>
        {node && (
          <>
            <button
              type="button"
              className="secondary"
              disabled={action.busy || !node.online}
              title="請節點顯示識別提示，方便在場上找到它"
              onClick={() => void action.run(() => apiSend("POST", `${path}/identify`))}
            >
              識別
            </button>
            <button
              type="button"
              className="secondary"
              disabled={action.busy}
              onClick={async () => {
                if (await askConfirm(`確定移除 ${node.label || node.station} 的節點？移除後需重新配對。`))
                  void action.run(async () => {
                    await apiSend("DELETE", path);
                    await refresh();
                  });
              }}
            >
              移除
            </button>
          </>
        )}
      </div>
      <ErrorText>{action.error}</ErrorText>
    </section>
  );
}
