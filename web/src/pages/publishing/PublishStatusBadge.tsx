import { useEffect, useState } from "react";
import { getPublishingStatus, type PublishTarget } from "../../api";
import { translate } from "../../messages";

export const targetNames = { scoreboard: "Scoreboard", tba: "The Blue Alliance" };

export function usePublishingStatus(delayMs: number) {
  const [targets, setTargets] = useState<PublishTarget[]>([]);
  const [error, setError] = useState("");
  useEffect(() => {
    // A zero delay means the caller has no use for the status, such as a role that cannot read it.
    if (delayMs <= 0) return undefined;
    let active = true;
    let timer: number | undefined;
    async function poll() {
      try {
        const status = await getPublishingStatus();
        if (active) {
          setTargets(status.targets);
          setError("");
        }
      } catch (failure) {
        if (active) {
          setTargets([]);
          setError(failure instanceof Error ? failure.message : "無法取得上傳狀態");
        }
      } finally {
        if (active) timer = window.setTimeout(poll, delayMs);
      }
    }
    void poll();
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [delayMs]);
  return { targets, error };
}

export function PublishStatusBadge() {
  const { targets } = usePublishingStatus(5000);
  return (
    <>
      {targets
        .filter((target) => target.enabled)
        .map((target) => {
          const failed = target.stopped || Boolean(target.lastError);
          return (
            <span
              key={target.name}
              className={"badge " + (failed ? "danger" : target.pending ? "warn" : "")}
              title={translate(target.lastError)}
            >
              {targetNames[target.name]} {failed ? "上傳失敗" : target.pending ? "等待上傳" : "已同步"}
            </span>
          );
        })}
    </>
  );
}
