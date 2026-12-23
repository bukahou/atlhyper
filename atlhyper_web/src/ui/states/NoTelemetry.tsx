"use client";

/**
 * 这个集群没有装遥测（采集器与 ClickHouse）：链路、日志、指标、SLO 本来就没有。与「没取到」「还没有数据」是三回事，
 * 由后端判（各信号的新鲜度给 not_installed），这里只管怎么说：整页靠遥测的由外壳换成一句（见 nav 的 needsTelemetry），
 * 别的页里靠遥测的那几块各写一句，都不给重试——重试多少次也不会有。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { signalFreshnessQuery } from "@/queries/observe-freshness";
import { Icon } from "@/ui/primitives/icons";
import { Empty } from "@/ui/primitives/layout";

/** 后端明确说没有装才算；还没取到、旧版 Agent 没说的都不算 */
export function useNoTelemetry(): boolean {
  const { clusterId } = useCurrentCluster();
  const fresh = useQuery({ ...signalFreshnessQuery(clusterId), enabled: clusterId !== "" });
  return fresh.data?.signals.some((s) => s.status === "not_installed") ?? false;
}

/** 一块里的那一句 */
export function NoTelemetry() {
  const { t } = useI18n();
  return <Empty>{t.ui.states.noTelemetryShort}</Empty>;
}

/** 整页：代替整页靠遥测的那一页 */
export function NoTelemetryPage() {
  const { t } = useI18n();
  const s = t.ui.states;
  return (
    <main className="content">
      <section className="card c12">
        <div className="card-bd">
          <div className="lock" role="status">
            <Icon name="gauge" />
            <b>{s.noTelemetryTitle}</b>
            <span>{s.noTelemetryDesc}</span>
            <span>{s.noTelemetryHow}</span>
          </div>
        </div>
      </section>
    </main>
  );
}
