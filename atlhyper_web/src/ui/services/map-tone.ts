import type { ServiceMapView } from "@/api/observe-services";

/** 依赖图一块的颜色，边框与圆点用同一个：有没好的事件的是出问题的那一块（图例的红），其余按后端给的状态 */
export function mapNodeTone(n: Pick<ServiceMapView["nodes"][number], "incidentId" | "status">): "" | "warn" | "crit" {
  if (n.incidentId) return "crit";
  const { tone } = n.status;
  return tone === "warn" || tone === "crit" ? tone : "";
}
