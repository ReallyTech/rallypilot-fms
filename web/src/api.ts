import type { Condition, FieldSnapshot } from "./field";

export type Role = "admin" | "fta" | "scorekeeper" | "head_ref" | "referee";

export interface User {
  id: number;
  username: string;
  role: Role;
  disabled: boolean;
}

export interface Health {
  status: string;
  version: string;
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
    readonly conditions: Condition[] = [],
    /** The problem's type, for the few failures a page handles specially. */
    readonly problemType: string = "",
  ) {
    super(message);
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, {
    ...init,
    headers: init?.body ? { "Content-Type": "application/json" } : undefined,
  });
  if (!response.ok) {
    const problem = await response.json().catch(() => null);
    throw new ApiError(
      response.status,
      problem?.detail ?? `要求失敗（${response.status}）`,
      problem?.conditions,
      problem?.type,
    );
  }
  return response.status === 204 ? (undefined as T) : response.json();
}

export const apiGet = <T>(path: string) => request<T>(path);

export const apiSend = <T = unknown>(method: string, path: string, body?: unknown) =>
  request<T>(path, { method, body: body === undefined ? undefined : JSON.stringify(body) });

export const getHealth = () => request<Health>("/api/v1/health");

export const getMe = () => request<User>("/api/v1/auth/me");

export const login = (username: string, password: string) =>
  request<User>("/api/v1/auth/login", {
    method: "POST",
    body: JSON.stringify({ username, password }),
  });

export const logout = () => request<void>("/api/v1/auth/logout", { method: "POST" });

export const fieldCommand = (body: Record<string, unknown>) =>
  request<FieldSnapshot>("/api/v1/field/commands", {
    method: "POST",
    body: JSON.stringify(body),
  });

export type ButtonSource = "none" | "node" | "plc";
export interface FieldDevices {
  manageNetwork: boolean;
  driverStationLite: boolean;
  prestartTimeoutSeconds: number;
  accessPoint: {
    enabled: boolean;
    address: string;
    channel: number;
    passwordSet: boolean;
    password?: string;
  };
  router: {
    enabled: boolean;
    address: string;
    username: string;
    deviceTemplate: string;
    gatewayHost: number;
    passwordSet: boolean;
    password?: string;
  };
  plc: { enabled: boolean; address: string; unitId: number };
  buttonSources: ButtonSource[];
}
export interface DeviceStatus {
  enabled: boolean;
  state: "disabled" | "unknown" | "ok" | "configuring" | "error";
  error?: string;
  checkedAt: string;
}
export interface DevicesStatus {
  network: {
    accessPoint: DeviceStatus;
    router: DeviceStatus;
    wifi: {
      team: number;
      linked: boolean;
      quality: number;
      signalNoiseDb: number;
      rxMbps: number;
      txMbps: number;
      bandwidthMbps: number;
    }[];
  };
  plc: {
    enabled: boolean;
    connected: boolean;
    healthy: boolean;
    error?: string;
    cycleMs: number;
    lastGoodAt: string;
  };
}
export interface StationNode {
  id: string;
  station: string;
  label: string;
  online: boolean;
  ip: string;
  lastSeen: string;
  lastReport?: {
    connected: boolean;
    eStopPressed: boolean;
    aStopPressed: boolean;
    eStopPresses: number;
    aStopPresses: number;
  };
  software?: string;
}
export interface StationNodes {
  nodes: StationNode[];
  pending: { code: string; ip: string; connectedAt: string }[];
}
export interface WpaKey {
  number: number;
  wpaKey: string;
}
export const getDevices = () => apiGet<FieldDevices>("/api/v1/field/devices");
export const saveDevices = (settings: FieldDevices) => apiSend("PUT", "/api/v1/field/devices", settings);
export const getDevicesStatus = () => apiGet<DevicesStatus>("/api/v1/field/devices/status");
export const testDevice = (device: "access_point" | "router" | "plc") =>
  apiSend("POST", "/api/v1/field/devices/test", { device });
export const getStationNodes = () => apiGet<StationNodes>("/api/v1/station-nodes");
export const getWpaKeys = () => apiGet<{ keys: WpaKey[] }>("/api/v1/teams/wpa-keys");
export const putWpaKey = (number: number, wpaKey: string) =>
  apiSend<WpaKey>("PUT", "/api/v1/teams/" + number + "/wpa-key", { wpaKey });
