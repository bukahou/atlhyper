"use client";

/** TiDB 整个集群的存储（当主的 PD 说的）：存储节点、副本齐不齐；空间在旁边的仪表上。别的种类没有这一块 */
import type { MiddlewareSystem } from "@/api/middleware";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { Card, CardBody, Kv } from "@/ui/primitives/layout";

export function StorageCard({ system: x }: { system: MiddlewareSystem }) {
  const { t } = useI18n();
  const s = t.ui.middleware.storage;
  const d = x.storage;
  if (!d) return null;
  const some = (n: number, text: string, tone: string) => n > 0 && <span key={text} className={tone}>{fill(text, { n })}</span>;
  const replicas = [some(d.regionsMissingPeer, s.replicasMissing, "t-warn"), some(d.regionsDownPeer, s.replicasDown, "t-warn")].filter(Boolean);
  const stores = (
    <span className="row wrap">
      <span>{fill(s.storesUp, { n: d.storesUp })}</span>
      {some(d.storesDown, s.storesDown, "t-crit")}
      {some(d.storesDisconnected, s.storesSilent, "t-warn")}
      {some(d.storesUnhealthy, s.storesUnhealthy, "t-warn")}
      {some(d.storesLowSpace, s.storesLow, "t-warn")}
    </span>
  );
  return (
    <Card title={s.title} className="c5">
      <CardBody>
        <Kv
          rows={[
            [s.stores, stores],
            [s.replicas, replicas.length > 0 ? <span className="row wrap">{replicas}</span> : s.replicasFine],
          ]}
        />
      </CardBody>
    </Card>
  );
}
