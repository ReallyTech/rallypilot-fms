import { useEffect, useState } from "react";
import { apiGet } from "../../api";
import { Card, ErrorText, formatTimestamp } from "../../ui";

interface SystemInfo {
  version: string;
  uptimeSeconds: number;
  dataDir?: string;
  databaseBytes: number;
  lastBackup?: { name: string; modifiedAt: number };
  freeDiskBytes?: number;
  addresses: string[];
  fieldAddress?: string;
  hasFieldAddress: boolean;
  displays: number;
  scoringPanels: number;
  fieldStreams: number;
}

const refreshMs = 5000;
/** Below this the drive may fill during an event, with a backup after every match. */
const lowDiskBytes = 1 << 30;

function sizeText(bytes: number): string {
  if (bytes >= 1 << 30) return `${(bytes / (1 << 30)).toFixed(1)} GB`;
  if (bytes >= 1 << 20) return `${(bytes / (1 << 20)).toFixed(1)} MB`;
  return `${Math.ceil(bytes / 1024)} KB`;
}

function uptimeText(seconds: number): string {
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  return `${days > 0 ? `${days} 天 ` : ""}${hours} 小時 ${minutes} 分`;
}

/** The read-only 系統 tab: what runs, where the data lives, and whether this host is ready for the field. */
export function SystemPanel() {
  const [info, setInfo] = useState<SystemInfo | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    const load = () =>
      apiGet<SystemInfo>("/api/v1/system")
        .then((loaded) => {
          setInfo(loaded);
          setError("");
        })
        .catch(() => setError("無法讀取系統資訊"));
    load();
    const timer = window.setInterval(load, refreshMs);
    return () => window.clearInterval(timer);
  }, []);

  if (!info) {
    return (
      <Card>
        <ErrorText>{error}</ErrorText>
        {!error && "載入中"}
      </Card>
    );
  }
  const lowDisk = info.freeDiskBytes !== undefined && info.freeDiskBytes < lowDiskBytes;
  return (
    <div className="system-grid">
      <Card title="程式">
        <dl className="system-facts">
          <dt>版本</dt>
          <dd>{info.version}</dd>
          <dt>已執行</dt>
          <dd>{uptimeText(info.uptimeSeconds)}</dd>
        </dl>
      </Card>
      <Card title="資料">
        <dl className="system-facts">
          <dt>資料夾</dt>
          <dd>
            <code>{info.dataDir || "—"}</code>
          </dd>
          <dt>資料庫大小</dt>
          <dd>{sizeText(info.databaseBytes)}</dd>
          <dt>最近一次備份</dt>
          <dd>
            {info.lastBackup ? (
              <>
                {formatTimestamp(new Date(info.lastBackup.modifiedAt * 1000).toISOString())} <code>{info.lastBackup.name}</code>
              </>
            ) : (
              "尚無備份"
            )}
          </dd>
          <dt>硬碟剩餘空間</dt>
          <dd>
            {info.freeDiskBytes === undefined ? (
              "—"
            ) : (
              <span className={lowDisk ? "badge warn" : undefined}>
                {sizeText(info.freeDiskBytes)}
                {lowDisk && "，空間不足"}
              </span>
            )}
          </dd>
        </dl>
      </Card>
      <Card title="網路">
        <dl className="system-facts">
          <dt>場地位址</dt>
          <dd>
            {info.fieldAddress ? (
              <span className={info.hasFieldAddress ? "badge ok" : "badge warn"}>
                {info.fieldAddress} {info.hasFieldAddress ? "已設定" : "這台主機沒有"}
              </span>
            ) : (
              "未指定（DS 在所有網路介面監聽）"
            )}
          </dd>
          <dt>這台主機的 IP</dt>
          <dd>{info.addresses.length > 0 ? info.addresses.join("、") : "—"}</dd>
        </dl>
      </Card>
      <Card title="連線">
        <dl className="system-facts">
          <dt>顯示器</dt>
          <dd>{info.displays} 台</dd>
          <dt>記分平板</dt>
          <dd>{info.scoringPanels} 台</dd>
          <dt>即時資料連線</dt>
          <dd>{info.fieldStreams} 個</dd>
        </dl>
      </Card>
    </div>
  );
}
