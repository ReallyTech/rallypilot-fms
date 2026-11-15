import { useEffect, useState } from "react";
import type { DisplayProps } from "./registry";
import { Screens } from "./Screens";
import { Stage } from "./Stage";
import { parseDisplayMessage, useTopicConnection, type DisplayMessage } from "./topics";
import "./displays.css";

export interface ManagedDisplay {
  id: string;
  label: string;
  type: string;
  params: Record<string, string>;
}

/** No 0, O, 1 or I: someone reads this off a screen across a room. */
const pairingAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789";
const pairingCodeLength = 4;
const pairingCodeStorageKey = "rallypilot-display-code";

const firstRetryMs = 500;
const longestRetryMs = 15000;
const healthCheckMs = 15000;
const staleAfterMs = 60000;
const identifyMs = 10000;
const pairingBackground = "#111827";

/**
 * Lives in sessionStorage because each window has its own. localStorage and cookies are
 * shared across windows, so two screens on one device would take the same identity.
 */
function pairingCode(): string {
  const stored = sessionStorage.getItem(pairingCodeStorageKey);
  if (stored) {
    return stored;
  }
  const randomBytes = crypto.getRandomValues(new Uint8Array(pairingCodeLength));
  const code = Array.from(randomBytes, (value) => pairingAlphabet[value % pairingAlphabet.length]).join("");
  sessionStorage.setItem(pairingCodeStorageKey, code);
  return code;
}

async function serverVersion(): Promise<string> {
  const response = await fetch("/api/v1/health");
  const health: { version: string } = await response.json();
  return health.version;
}

function reportViewport(socket: WebSocket) {
  if (socket.readyState === WebSocket.OPEN) {
    socket.send(JSON.stringify({ width: window.innerWidth, height: window.innerHeight }));
  }
}

/** A display's link to the server: configuration, pairing, and repairing itself. */
export function ManagedScreen({ params: initialParams }: DisplayProps) {
  const { receive, resetSequences } = useTopicConnection();
  const [params, setParams] = useState(initialParams);
  const [code] = useState(pairingCode);
  const [deviceAddress, setDeviceAddress] = useState("");
  const [identifying, setIdentifying] = useState(false);

  useEffect(() => {
    let stopped = false;
    let socket: WebSocket;
    let retryDelay = firstRetryMs;
    let retryTimer = 0;
    let identifyTimer = 0;
    let lastMessageAt = Date.now();
    let loadedVersion = "";
    serverVersion().then((version) => {
      loadedVersion = version;
    }).catch(() => undefined);

    function handleMessage(message: DisplayMessage) {
      receive(message);
      lastMessageAt = Date.now();
      if (message.ip) {
        setDeviceAddress(message.ip);
      }
      if (message.type === "reload") {
        location.reload();
      } else if (message.type === "identify") {
        setIdentifying(true);
        window.clearTimeout(identifyTimer);
        identifyTimer = window.setTimeout(() => setIdentifying(false), identifyMs);
      } else if ((message.type === "config" || message.type === "pair") && message.display?.type) {
        // The address shows the full settings, so what is on screen can be copied.
        const next = new URLSearchParams(message.display.params ?? {});
        next.set("type", message.display.type);
        if (message.display.id) {
          next.set("id", message.display.id);
        }
        history.replaceState(null, "", `/display?${next}`);
        setParams(next);
      }
    }

    function connect() {
      const query = new URLSearchParams(location.search);
      query.set("code", code);
      const scheme = location.protocol === "https:" ? "wss" : "ws";
      socket = new WebSocket(`${scheme}://${location.host}/api/v1/displays/connect?${query}`);
      socket.onopen = () => {
        resetSequences();
        retryDelay = firstRetryMs;
        reportViewport(socket);
      };
      socket.onmessage = (event) => handleMessage(parseDisplayMessage(event.data));
      socket.onclose = () => {
        if (!stopped) {
          retryTimer = window.setTimeout(connect, retryDelay);
          retryDelay = Math.min(retryDelay * 2, longestRetryMs);
        }
      };
    }
    connect();

    // A new server version reloads the page. A long silence only reconnects: a
    // reload while the server is down would leave the browser's error page on
    // screen, and reconnecting keeps the last picture up meanwhile.
    const healthTimer = window.setInterval(() => {
      reportViewport(socket);
      const stale = Date.now() - lastMessageAt > staleAfterMs;
      serverVersion()
        .then((version) => {
          if (stale) {
            socket.close();
          }
          if (loadedVersion && version !== loadedVersion) {
            location.reload();
          }
        })
        .catch(() => undefined);
    }, healthCheckMs);

    return () => {
      stopped = true;
      window.clearTimeout(retryTimer);
      window.clearTimeout(identifyTimer);
      window.clearInterval(healthTimer);
      socket.close();
    };
  }, [code, receive, resetSequences]);

  return (
    <>
      {params.get("type") ? (
        <Screens params={params} />
      ) : (
        <Stage background={pairingBackground}>
          <div className="screen-center">
            <h1>Pair this display</h1>
            <strong className="big-number pair-code">{code}</strong>
            <p>{deviceAddress}</p>
            <p>Enter this code on the Displays page of the operator console.</p>
          </div>
        </Stage>
      )}
      {identifying && <div className="identify-screen">{params.get("id") || code}</div>}
    </>
  );
}
