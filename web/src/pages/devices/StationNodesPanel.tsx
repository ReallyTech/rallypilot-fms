import { useEffect, useState } from "react";
import { apiSend, getStationNodes, type StationNodes, type StationNode } from "../../api";
import { Card, ErrorText, stationNames, useAction } from "../../ui";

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
      {data.pending.length === 0 && <p>沒有等待配對的節點</p>}
      {data.pending.map((pending) => (
        <NodeEditor
          key={pending.code}
          code={pending.code}
          description={`${pending.code} · ${pending.ip} · ${pending.connectedAt}`}
          refresh={refresh}
        />
      ))}
      <h3>已配對</h3>
      {data.nodes.map((node) => (
        <NodeEditor
          key={node.id}
          node={node}
          description={`${node.ip} · 最後回報 ${node.lastSeen}`}
          refresh={refresh}
        />
      ))}
    </Card>
  );
}
function NodeEditor({
  node,
  code,
  description,
  refresh,
}: {
  node?: StationNode;
  code?: string;
  description: string;
  refresh: () => Promise<void>;
}) {
  const [station, setStation] = useState(node?.station || "R1");
  const [label, setLabel] = useState(node?.label || "");
  const action = useAction();
  const path = `/api/v1/station-nodes/${encodeURIComponent(node?.id ?? "")}`;
  return (
    <section className="node-row">
      <p>
        {node && (
          <>
            <span className={`device-dot ${node.online ? "good" : "bad"}`} />
            {node.online ? "線上" : "離線"} · {node.station} · {node.label} ·{" "}
          </>
        )}
        {description}
      </p>
      {node?.lastReport && (
        <p>
          Pico：{node.lastReport.connected ? "已連線" : "未連線"} · E-stop：
          {node.lastReport.eStopPressed ? "已按下" : "放開"}（{node.lastReport.eStopPresses} 次） · A-stop：
          {node.lastReport.aStopPressed ? "已按下" : "放開"}（{node.lastReport.aStopPresses} 次）
        </p>
      )}
      {node?.software && <p>軟體：{node.software}</p>}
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
        <input value={label} onChange={(event) => setLabel(event.target.value)} />
      </label>
      <button
        type="button"
        disabled={action.busy}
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
        {node ? "變更站位" : "配對"}
      </button>
      {node && (
        <>
          <button
            type="button"
            disabled={action.busy}
            onClick={() => void action.run(() => apiSend("POST", `${path}/identify`))}
          >
            識別
          </button>
          <button
            type="button"
            disabled={action.busy}
            onClick={() => {
              if (window.confirm(`確定移除 ${node.label || node.station}？`))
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
      <ErrorText>{action.error}</ErrorText>
    </section>
  );
}
