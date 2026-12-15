import { useEffect, useState } from "react";
import { apiGet, type User } from "../api";
import { useField } from "../field";
import { PublishStatusBadge, usePublishingStatus } from "../pages/publishing/PublishStatusBadge";
import { Link } from "../router";
import type { Route } from "../routes";
import { Card, can } from "../ui";
import { fieldWarnings } from "./Shell";
import { menuGroups } from "./navigation";
import "./home.css";
import { matchName } from "../matchName";

interface ScheduledMatch {
  key: string;
  type: string;
  label: string;
  winner?: string;
  hidden?: boolean;
}

const matchTypeLabels: Record<string, string> = {
  practice: "練習賽",
  qualification: "資格賽",
  playoff: "聯盟賽",
};

/** The landing page behind the logo: where the event stands, and the way to each job. */
export function HomePage({ user, routes }: { user: User; routes: Route[] }) {
  const { snapshot, match, connected } = useField();
  const matches = useMatches();
  const warnings = fieldWarnings(snapshot, connected);
  const allowedPaths = new Set(routes.map((route) => route.path));
  const progress = Object.entries(matchTypeLabels)
    .map(([type, label]) => {
      const ofType = matches.filter((entry) => entry.type === type && !entry.hidden);
      return { type, label, total: ofType.length, done: ofType.filter((entry) => entry.winner).length };
    })
    .filter((entry) => entry.total > 0);

  const noSchedule = matches.length === 0;
  return (
    <>
      {noSchedule && allowedPaths.has("/event/wizard") && (
        <Card>
          <p>
            這場活動還沒有賽程。<Link href="/event/wizard">用設定精靈開始</Link>：活動設定、隊伍、賽程、啟用，一次走完。
          </p>
        </Card>
      )}
      <div className="home-kpis">
        <Card>
          <span className="kpi-label">目前比賽</span>
          <span className="kpi-value">{match?.match ? matchName(match.match) : "未載入"}</span>
          <span className="kpi-sub">
            {match?.match
              ? `紅 ${match.score.red.score} · 藍 ${match.score.blue.score}`
              : can(user, "fta", "scorekeeper")
                ? "到比賽控制載入下一場"
                : "等待場控載入下一場"}
          </span>
        </Card>
        {progress.map((entry) => (
          <Card key={entry.type}>
            <span className="kpi-label">{entry.label}</span>
            <span className="kpi-value">
              {entry.done} / {entry.total}
            </span>
            <span className="progress-bar" aria-hidden>
              <i style={{ width: `${(entry.done / entry.total) * 100}%` }} />
            </span>
          </Card>
        ))}
        <Card>
          <span className="kpi-label">場地</span>
          <span className={"kpi-value " + (warnings.length ? "warn-text" : "ok-text")}>
            {warnings.length ? `${warnings.length} 個警告` : "正常"}
          </span>
          {warnings.length > 0 && <span className="kpi-sub">{warnings[0]}</span>}
        </Card>
      </div>
      {can(user, "scorekeeper") && <PublishingSummary />}
      <Card title="前往">
        <div className="home-links">
          {menuGroups.map((group) => {
            const items = group.items.filter((item) => allowedPaths.has(item.path));
            if (items.length === 0) return null;
            return (
              <div key={group.title}>
                <h3>{group.title}</h3>
                {items.map((item) => (
                  <Link key={item.path} href={item.path} className="home-link">
                    <item.icon className="icon" aria-hidden />
                    {item.label}
                  </Link>
                ))}
              </div>
            );
          })}
        </div>
      </Card>
    </>
  );
}

const publishingPollMs = 5000;

function PublishingSummary() {
  const { targets } = usePublishingStatus(publishingPollMs);
  const anyEnabled = targets.some((target) => target.enabled);
  return (
    <Card title="上傳">
      <div className="badges">
        {anyEnabled ? <PublishStatusBadge /> : <span className="muted">尚未啟用上傳。</span>}
        <Link href="/settings?tab=upload">上傳設定</Link>
      </div>
    </Card>
  );
}

function useMatches(): ScheduledMatch[] {
  const [matches, setMatches] = useState<ScheduledMatch[]>([]);
  const stage = useField().match?.stage;
  useEffect(() => {
    apiGet<{ matches: ScheduledMatch[] }>("/api/v1/matches")
      .then((data) => setMatches(data.matches))
      .catch(() => undefined);
  }, [stage]);
  return matches;
}
