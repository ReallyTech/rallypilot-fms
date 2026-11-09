import type { ComponentType } from "react";
import { ManagedScreen, displayTypes } from "./ManagedScreen";
export interface DisplayProps {
  params: URLSearchParams;
}
export const displays: Record<string, ComponentType<DisplayProps>> = Object.fromEntries(
  ["", ...displayTypes].map((type) => [type, ManagedScreen]),
);
