import { useEffect, useState } from "react";
import { apiGet, getDevices, getPublishingSettings, getUsers, type FieldDevices, type PublishingSettings, type User } from "../../api";
import { Link } from "../../router";
import { Card, ErrorText, roleLabels, useAction } from "../../ui";

/** The roles an event needs someone signed in as, in the order the field runs. */
const neededRoles = ["scorekeeper", "fta", "head_ref", "referee", "scorer"] as const;

interface Readiness {
  users: User[];
  devices: FieldDevices;
  displays: number;
  publishing: PublishingSettings;
}

/**
 * Everything an event needs beyond its schedule, each with where it stands and a
 * link to its own page: accounts, the field network, displays and uploads.
 */
export function ReadinessCheck() {
  const [readiness, setReadiness] = useState<Readiness | null>(null);
  const { error, run } = useAction();
  useEffect(() => {
    void run(async () => {
      const [users, devices, displays, publishing] = await Promise.all([
        getUsers(),
        getDevices(),
        apiGet<{ displays: unknown[] }>("/api/v1/displays"),
        getPublishingSettings(),
      ]);
      setReadiness({ users: users.users, devices, displays: displays.displays.length, publishing });
    });
  }, [run]);
  if (!readiness) return <ErrorText>{error || "載入中"}</ErrorText>;

  const active = readiness.users.filter((user) => !user.disabled);
  const missingRoles = neededRoles.filter((role) => !active.some((user) => user.role === role));
  const { devices, publishing } = readiness;
  const fieldParts = [
    ["基地台", devices.accessPoint.enabled],
    ["路由器", devices.router.enabled],
    ["PLC", devices.plc.enabled],
  ] as const;
  const uploads = [
    ["Scoreboard", publishing.scoreboard.enabled],
    ["TBA", publishing.tba.enabled],
  ] as const;

  return (
    <div className="readiness">
      <ReadinessItem
        title="帳號"
        href="/settings?tab=accounts"
        ok={missingRoles.length === 0}
        summary={neededRoles
          .map((role) => `${roleLabels[role]} ${active.filter((user) => user.role === role).length}`)
          .join("・")}
        note={missingRoles.length > 0 ? `還沒有${missingRoles.map((role) => roleLabels[role]).join("、")}帳號` : ""}
      />
      <ReadinessItem
        title="場地網路"
        href="/settings?tab=network"
        ok={fieldParts.some(([, enabled]) => enabled)}
        summary={fieldParts.map(([name, enabled]) => `${name} ${enabled ? "已啟用" : "未啟用"}`).join("・")}
        note={fieldParts.some(([, enabled]) => enabled) ? "" : "沒有啟用任何場地設備；只用模擬或手動比賽時可略過"}
      />
      <ReadinessItem
        title="顯示器"
        href="/displays"
        ok={readiness.displays > 0}
        summary={`已設定 ${readiness.displays} 台`}
        note={readiness.displays > 0 ? "" : "還沒有設定任何顯示器"}
      />
      <ReadinessItem
        title="上傳"
        href="/settings?tab=upload"
        ok={uploads.some(([, enabled]) => enabled)}
        summary={uploads.map(([name, enabled]) => `${name} ${enabled ? "已啟用" : "未啟用"}`).join("・")}
        note={uploads.some(([, enabled]) => enabled) ? "" : "成績不會上傳到任何網站"}
      />
    </div>
  );
}

function ReadinessItem({
  title,
  href,
  ok,
  summary,
  note,
}: {
  title: string;
  href: string;
  ok: boolean;
  summary: string;
  note: string;
}) {
  return (
    <Card
      title={
        <>
          {title} <span className={ok ? "badge ok" : "badge warn"}>{ok ? "已設定" : "待確認"}</span>
        </>
      }
    >
      <p>{summary}</p>
      {note && <p className="warning">{note}</p>}
      <Link href={href}>前往{title}設定 →</Link>
    </Card>
  );
}
