"use client";

/**
 * 这个服务背后工作负载、它的 ReplicaSet 与 Pod 的 K8s 事件（详情接口给，新的在前）。
 */
import type { ServiceDetailView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import type { Tone } from "@/types/tone";
import { Dot, UiLink } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";
import { paths } from "@/lib/paths";

const SEVERITY_TONE: Record<string, Tone> = { critical: "crit", error: "crit", warning: "warn", info: "" };

export function ServiceEvents({ detail }: { detail: ServiceDetailView }) {
  const { t } = useI18n();
  const e = t.ui.services.detail.events;
  const now = useNow(60_000);
  return (
    <Card title={e.title} aside={<UiLink href={paths.resources("event")}>{e.all} →</UiLink>} className="c12">
      {!detail.workload ? (
        <Empty>{e.noWorkload}</Empty>
      ) : detail.events.length === 0 ? (
        <Empty>{e.empty}</Empty>
      ) : (
        detail.events.map((ev, i) => (
          <div key={`${ev.kind}/${ev.name}/${ev.reason}/${ev.eventTime}/${i}`} className={`inc${ev.severity === "info" ? " done" : ""}`}>
            <Dot tone={SEVERITY_TONE[ev.severity] ?? ""} />
            <b>
              <span className="mono">{ev.reason}</span>
              {ev.count > 1 && ` × ${ev.count}`}
            </b>
            <span>
              {shortDateTime(ev.eventTime, now)} · {ev.kind} {ev.name} · {ev.message}
            </span>
          </div>
        ))
      )}
    </Card>
  );
}
