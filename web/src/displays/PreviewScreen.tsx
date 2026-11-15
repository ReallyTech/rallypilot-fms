import { useEffect } from "react";
import { Screens } from "./Screens";
import { parseDisplayMessage, useTopicConnection } from "./topics";
import type { DisplayProps } from "./registry";

/** A preview follows public topics without appearing among managed devices. */
export function PreviewScreen({ params }: DisplayProps) {
  const { receive, resetSequences } = useTopicConnection();
  const type = params.get("type") ?? "audience";
  useEffect(() => {
    let stopped = false;
    let socket: WebSocket;
    let retryDelay = 500;
    let retryTimer = 0;
    function connect() {
      const scheme = location.protocol === "https:" ? "wss" : "ws";
      socket = new WebSocket(`${scheme}://${location.host}/api/v1/displays/watch?type=${encodeURIComponent(type)}`);
      socket.onopen = () => {
        resetSequences();
        retryDelay = 500;
      };
      socket.onmessage = (event) => receive(parseDisplayMessage(event.data));
      socket.onclose = () => {
        if (!stopped) {
          retryTimer = window.setTimeout(connect, retryDelay);
          retryDelay = Math.min(retryDelay * 2, 15000);
        }
      };
    }
    connect();
    return () => {
      stopped = true;
      window.clearTimeout(retryTimer);
      socket.close();
    };
  }, [type, receive, resetSequences]);
  return <Screens params={params} />;
}
