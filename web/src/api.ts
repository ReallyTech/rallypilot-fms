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
    throw new ApiError(response.status, problem?.detail ?? `要求失敗（${response.status}）`, problem?.conditions, problem?.type);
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
