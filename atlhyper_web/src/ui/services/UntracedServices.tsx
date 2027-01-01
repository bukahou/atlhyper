"use client";

/** 没有链路数据的服务：平时收成一行，写明几个；点开、或正在筛时列出来（先后由后端给）。点一行进服务详情 */
import type { ServiceRow } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { FoldCard } from "@/ui/primitives/FoldCard";
import { UntracedServicesTable } from "./UntracedServicesTable";

export function UntracedServices({ rows, filtering }: { rows: ServiceRow[]; /** 正在筛：剩下的直接列出来，不用再点 */ filtering: boolean }) {
  const s = useI18n().t.ui.services.untraced;
  if (rows.length === 0) return null;
  return (
    <FoldCard title={fill(s.count, { n: rows.length })} summary={<span>{s.aside}</span>} open={filtering}>
      <UntracedServicesTable rows={rows} />
    </FoldCard>
  );
}
