import { Screens } from "./Screens";
import type { DisplayProps } from "./registry";
/** Audience scenes share the same rendering and data contracts as pit screens. */
export function AudienceDisplay({ params }: DisplayProps) {
  return <Screens params={params} />;
}
