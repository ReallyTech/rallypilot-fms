import type { ComponentType } from "react";
import { AudienceDisplay } from "./AudienceDisplay";

/** A display reads everything about itself from the URL. */
export interface DisplayProps {
  params: URLSearchParams;
}

/** Every display type, selected by /display?type=. Add new displays here. */
export const displays: Record<string, ComponentType<DisplayProps>> = {
  audience: AudienceDisplay,
};
