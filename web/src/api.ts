import type { Condition, FieldSnapshot } from "./field";
import { problemMessage, translate } from "./messages";

export type Role = "admin" | "fta" | "scorekeeper" | "head_ref" | "referee" | "scorer";

export interface User {
  id: number;
  username: string;
  role: Role;
  disabled: boolean;
  /** The side a scorer is bound to; absent lets them score either. */
  alliance?: "red" | "blue";
  lastLoginAt?: number;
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
    if (
      response.status === 401 &&
      !["/api/v1/auth/login", "/api/v1/auth/logout", "/api/v1/auth/setup"].includes(path)
    ) {
      unauthorizedHandler?.();
    }
    const problem = await response.json().catch(() => null);
    throw new ApiError(
      response.status,
      problemMessage(problem, `要求失敗（${response.status}）`),
      (problem?.conditions ?? []).map((condition: Condition) => ({ ...condition, message: translate(condition.message) })),
      problem?.type,
    );
  }
  // 202 Accepted and 204 No Content come without a body.
  const text = await response.text();
  return (text ? JSON.parse(text) : undefined) as T;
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

export type ButtonSource = "none" | "node" | "plc" | "teamsign";
export interface FieldDevices {
  manageNetwork: boolean;
  driverStationLite: boolean;
  networkTimeoutSeconds: number;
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
  plc: { enabled: boolean; address: string; unitId: number; points?: Record<string, number> };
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
    seq: number;
    software: string;
    buttons: {
      connected: boolean;
      eStopPressed: boolean;
      aStopPressed: boolean;
      eStopPresses: number;
      aStopPresses: number;
    };
  } | null;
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
/** Tests a device with the settings given, saved or not, or with the saved ones when none are given. */
export const testDevice = (device: "access_point" | "router" | "plc", settings?: FieldDevices) =>
  apiSend("POST", "/api/v1/field/devices/test", { device, settings });
export const getStationNodes = () => apiGet<StationNodes>("/api/v1/station-nodes");
export const getWpaKeys = () => apiGet<{ keys: WpaKey[] }>("/api/v1/teams/wpa-keys");
/** Gives every team a new short key; radios already set up must be set up again. */
export const regenerateWpaKeys = () => apiSend<{ keys: WpaKey[] }>("POST", "/api/v1/teams/wpa-keys/regenerate");
export const putWpaKey = (number: number, wpaKey: string) =>
  apiSend<WpaKey>("PUT", "/api/v1/teams/" + number + "/wpa-key", { wpaKey });

export interface ReportData {
  eventName: string;
  title: string;
  generatedAt: string;
  columns: string[];
  rows: string[][];
  notes: string[];
}
export function getReport(name: string): Promise<ReportData> {
  return request<ReportData>(`/api/v1/reports/${encodeURIComponent(name)}`);
}

export interface PublishingSettings {
  scoreboard: {
    enabled: boolean;
    baseUrl: string;
    eventKey: string;
    keyId: string;
    secretSet: boolean;
    secret?: string | null;
  };
  tba: {
    enabled: boolean;
    eventCode: string;
    authId: string;
    authSecretSet: boolean;
    authSecret?: string | null;
    readKeySet: boolean;
    readKey?: string | null;
  };
}
export interface PublishTarget {
  name: "scoreboard" | "tba";
  enabled: boolean;
  pending: boolean;
  stopped: boolean;
  lastAttemptAt: number;
  lastSuccessAt: number;
  lastRevision: number;
  lastError?: string;
  nextAttemptAt?: number;
}
export interface TbaImportResult {
  number: number;
  updated: boolean;
  avatar: boolean;
  error?: string;
}
export const getPublishingSettings = () => apiGet<PublishingSettings>("/api/v1/publishing/settings");
export const savePublishingSettings = (settings: PublishingSettings) =>
  apiSend("PUT", "/api/v1/publishing/settings", settings);
export const getPublishingStatus = () => apiGet<{ targets: PublishTarget[] }>("/api/v1/publishing/status");
/** Tests a target with the settings given, saved or not, or with the saved ones when none are given. */
export const testPublishing = (target: PublishTarget["name"], settings?: PublishingSettings) =>
  apiSend<{ message: string }>("POST", "/api/v1/publishing/test", { target, settings });
export const resendPublishing = (target: PublishTarget["name"]) =>
  apiSend("POST", "/api/v1/publishing/resend", { target });
export const getPublishingPreview = () => apiGet<unknown>("/api/v1/publishing/preview");
export const importTbaTeams = (options: { teams?: number[]; overwrite?: boolean }) =>
  apiSend<{ teams: TbaImportResult[] }>("POST", "/api/v1/teams/import-tba", options);

/** A single console listener handles expired sessions across all pages. */
let unauthorizedHandler: (() => void) | undefined;
/** Registers the signed-in console's session expiry handler. */
export function onUnauthorized(handler?: () => void) {
  unauthorizedHandler = handler;
}
/** First-run availability, restricted to the FMS machine. */
export interface SetupStatus {
  needed: boolean;
  local: boolean;
}
/** Server-provided idle timeout bounds and absolute lifetime. */
export interface AuthSettings {
  idleMinutes: number;
  minIdleMinutes: number;
  maxIdleMinutes: number;
  maxHours: number;
}
/** An immutable audit event. */
export interface AuditEntry {
  id: number;
  at: number;
  actor: string;
  action: string;
  detail: string;
  remoteAddr: string;
}
/** A newly created account may include a one-time generated secret. */
export type CreatedUser = User & { password?: string };
/** Batch results retain generated secrets only in page memory. */
export interface BatchUsers {
  created: (User & { password: string })[];
  skipped: string[];
}
/** Reads first-run status without requiring a session. */
export const getSetup = () => apiGet<SetupStatus>("/api/v1/auth/setup");
/** Creates and signs in the first administrator. */
export const setupAdmin = (password: string) => apiSend<User>("POST", "/api/v1/auth/setup", { password });
/** Changes the current user's password. */
export const changePassword = (current: string, replacement: string) =>
  apiSend<void>("POST", "/api/v1/auth/password", { current, replacement });
/** Lists all operator accounts. */
export const getUsers = () => apiGet<{ users: User[] }>("/api/v1/users");
/** Creates an operator account. */
export const createUser = (username: string, role: Role, password: string) =>
  apiSend<CreatedUser>("POST", "/api/v1/users", { username, role, password });
/** Creates numbered accounts with generated passwords. */
export const createBatch = (prefix: string, from: number, count: number, role: Role) =>
  apiSend<BatchUsers>("POST", "/api/v1/users/batch", { prefix, from, count, role });
/** Updates role, account availability, or the side a scorer is bound to ("" for either). */
export const updateUser = (id: number, patch: { role?: Role; disabled?: boolean; alliance?: "" | "red" | "blue" }) =>
  apiSend<User>("PATCH", "/api/v1/users/" + id, patch);
/** Resets an account password, generating one when empty. */
export const resetPassword = (id: number, password: string) =>
  apiSend<{ password: string }>("POST", "/api/v1/users/" + id + "/password", { password });
/** Reads session timeout settings. */
export const getAuthSettings = () => apiGet<AuthSettings>("/api/v1/auth/settings");
/** Saves the idle timeout in minutes. */
export const saveAuthSettings = (idleMinutes: number) =>
  apiSend<AuthSettings>("PUT", "/api/v1/auth/settings", { idleMinutes });
/** Builds the shared audit listing and download URL. */
export function auditUrl(actor: string, action: string, before?: number, csv = false) {
  const params = new URLSearchParams({ actor, action, limit: "100" });
  if (before !== undefined) params.set("before", String(before));
  if (csv) params.set("format", "csv");
  return "/api/v1/audit?" + params;
}
/** Loads one page of audit events. */
export const getAudit = (actor: string, action: string, before?: number) =>
  apiGet<{ entries: AuditEntry[] }>(auditUrl(actor, action, before));

/** One recorded play in the match log list. */
export interface MatchLogRecording {
  key: string;
  play: number;
  label: string;
  /** Unix milliseconds; absent for plays recorded before start times were kept. */
  startedAtMs?: number;
  durationMs: number;
  /** Team per station, R1 to B3; 0 is an empty station. */
  teams: number[];
}

/** One station's samples, column by column; every array has one value per sample. */
export interface StationTrack {
  team: number;
  timeMs: number[];
  /** On/off states packed as bits; see matchLogFlags. */
  flags: number[];
  batteryVolts: number[];
  tripTimeMs: number[];
  missedPackets: number[];
  wrongStation: string[];
}

/** Everything recorded for one play. */
export interface MatchLog extends MatchLogRecording {
  stations: StationTrack[];
  score: { timeMs: number[]; red: number[]; blue: number[] };
}

/** One team's connection summary for one play. */
export interface TeamPlay {
  key: string;
  play: number;
  label: string;
  startedAtMs?: number;
  station: string;
  durationMs: number;
  /** Lowest battery while the robot was connected; 0 means it never connected. */
  minBatteryVolts: number;
  maxTripTimeMs: number;
  missedPackets: number;
  dsDrops: number;
  robotDrops: number;
  eStop: boolean;
  aStop: boolean;
  bypass: boolean;
}

/** Lists recorded plays, newest first. */
export const getMatchLogs = () => apiGet<{ recordings: MatchLogRecording[] }>("/api/v1/match-logs");
/** Loads every sample of one play. */
export const getMatchLog = (key: string, play: number) =>
  apiGet<MatchLog>(`/api/v1/match-logs/${encodeURIComponent(key)}/${play}`);
/** Summarizes every recorded play of one team, newest first. */
export const getTeamLogs = (team: number) => apiGet<{ team: number; plays: TeamPlay[] }>(`/api/v1/team-logs/${team}`);
/** Downloads one play's station samples, or its score with kind "score". */
export const telemetryCsvUrl = (key: string, play: number, kind: "stations" | "score" = "stations") =>
  `/api/v1/telemetry/${encodeURIComponent(key)}/${play}` + (kind === "score" ? "?kind=score" : "");
