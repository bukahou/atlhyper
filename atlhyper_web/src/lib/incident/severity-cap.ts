/**
 * 时间线 severity_capped 那一条写成一句（纯函数）：原因码、档位与副本数都是后端给的，这里只按码取模板、填数。
 */
import type { components } from "@/types/api.gen";
import { fillTemplate } from "./view-format";

type SeverityCap = components["schemas"]["SeverityCap"];

export function severityCapText(cap: SeverityCap, templates: Record<string, string>, severityNames: Record<string, string>, fallback: string): string {
  const template = templates[cap.reason];
  if (!template) return fallback;
  return fillTemplate(template, {
    risk: severityNames[cap.riskSeverity] ?? cap.riskSeverity,
    ceiling: severityNames[cap.ceiling] ?? cap.ceiling,
    available: cap.available,
    desired: cap.desired,
  });
}
