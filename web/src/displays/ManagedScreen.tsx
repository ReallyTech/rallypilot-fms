import { useEffect, useState } from "react";
import type { DisplayProps } from "./registry";
import { Screens } from "./Screens";
import { Stage } from "./Stage";
import "./displays.css";
export interface ManagedDisplay {
  id: string;
  label: string;
  type: string;
  params: Record<string, string>;
}
export const displayTypes = [
  "audience",
  "wall",
  "announcer",
  "queueing",
  "rankings",
  "bracket",
  "field_monitor",
  "station",
  "lower_third",
  "sponsors",
];
function pairingCode() {
  let code = sessionStorage.getItem("display-code");
  if (!code) {
    const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789";
    code = Array.from(crypto.getRandomValues(new Uint8Array(4)), (value) => alphabet[value % alphabet.length]).join("");
    sessionStorage.setItem("display-code", code);
  }
  return code;
}
export function ManagedScreen({ params: initial }: DisplayProps) {
  const [params, setParams] = useState(initial),
    [code] = useState(pairingCode),
    [ip, setIP] = useState(""),
    [identify, setIdentify] = useState(false);
  useEffect(() => {
    let stopped = false;
    let socket: WebSocket;
    let retry = 500;
    let timer = 0;
    let identifyTimer = 0;
    let lastData = Date.now();
    let loadedVersion = "";
    fetch("/api/v1/health")
      .then((response) => response.json())
      .then((health) => {
        loadedVersion = health.version;
      })
      .catch(() => {});
    function connect() {
      const query = new URLSearchParams(location.search);
      query.set("code", code);
      socket = new WebSocket(
        `${location.protocol === "https:" ? "wss" : "ws"}://${location.host}/api/v1/displays/connect?${query}`,
      );
      socket.onopen = () => {
        retry = 500;
        socket.send(JSON.stringify({ width: innerWidth, height: innerHeight }));
      };
      socket.onmessage = (event) => {
        lastData = Date.now();
        const message = JSON.parse(event.data);
        if (message.ip) setIP(message.ip);
        if ((message.type === "config" || message.type === "pair") && message.display?.type) {
          const display: ManagedDisplay = message.display;
          const next = new URLSearchParams(display.params);
          next.set("type", display.type);
          if (display.id) next.set("id", display.id);
          history.replaceState(null, "", `/display?${next}`);
          setParams(next);
        }
        if (message.type === "reload") location.reload();
        if (message.type === "identify") {
          setIdentify(true);
          clearTimeout(identifyTimer);
          identifyTimer = window.setTimeout(() => setIdentify(false), 10000);
        }
      };
      socket.onclose = () => {
        if (!stopped) {
          timer = window.setTimeout(connect, retry);
          retry = Math.min(retry * 2, 15000);
        }
      };
    }
    connect();
    const heartbeat = window.setInterval(() => {
      if (socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify({ width: innerWidth, height: innerHeight }));
      fetch("/api/v1/health")
        .then((response) => response.json())
        .then((health) => {
          if ((loadedVersion && health.version !== loadedVersion) || Date.now() - lastData > 60000) location.reload();
        })
        .catch(() => {
          if (Date.now() - lastData > 60000) location.reload();
        });
    }, 15000);
    return () => {
      stopped = true;
      clearTimeout(timer);
      clearTimeout(identifyTimer);
      clearInterval(heartbeat);
      socket.close();
    };
  }, [code]);
  return (
    <>
      {params.get("type") ? (
        <Screens params={params} />
      ) : (
        <Stage background="#111827">
          <div className="screen-center">
            <h1>Pair this display</h1>
            <strong className="pair-code">{code}</strong>
            <p>{ip}</p>
            <p>Open Displays on the operator console.</p>
          </div>
        </Stage>
      )}
      {identify && <div className="identify-screen">{params.get("id") || code}</div>}
    </>
  );
}
