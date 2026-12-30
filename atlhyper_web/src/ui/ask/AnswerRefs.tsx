"use client";

/**
 * 回答旁的「引用的数据」（右侧卡片：名称 · 指标、回答结束时的值、迷你曲线，点开去对应页）
 * 与回答下方的「你还可以」按钮。值与按钮都是后端随回答给的，这里只按 metric / code 出文字和去处。
 */
import { ServiceName } from "@/ui/identity/ServiceName";
import { useState } from "react";
import type { ChatAction, ChatRef, ChatRefs } from "@/types/ai-chat";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { formatBytes } from "@/lib/format";
import { Sparkline } from "@/ui/charts/Sparkline";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, UiLink } from "@/ui/primitives/basic";
import { parseResourceRef, paths } from "@/ui/paths";
import { ScaleModal } from "@/ui/resources/ops/DeploymentOps";
import { LockedAction } from "@/ui/states/Locked";
import { namespaceText } from "@/ui/services/outside";

/** 卡片点开去哪儿；没有页面的返回 null */
function refHref(r: ChatRef): string | null {
  switch (r.kind) {
    case "service":
      return r.namespace ? paths.service(r.namespace, r.name) : null;
    case "pod":
    case "deployment":
      return paths.resources(r.kind, { namespace: r.namespace, name: r.name });
    case "node":
      return paths.node(r.name);
    case "incident":
      return paths.incident(r.name);
    case "ingress":
      return paths.slo(r.name);
  }
}

function useRefValue() {
  const { t } = useI18n();
  const s = t.ui.ask.thread;
  const inc = t.ui.incidents;
  return (r: ChatRef): string => {
    switch (r.metric) {
      case "service.p95":
        return r.value === null ? "—" : msText(r.value, t.ui.services.units);
      case "node.memory":
        return r.value === null ? "—" : `${Math.round(r.value)}%`;
      case "ingress.error_rate":
        return r.value === null ? "—" : `${Math.round(r.value * 10) / 10}%`;
      case "pod.status":
        return fill(s.refPod, { status: r.status, n: r.value ?? 0 });
      case "pod.memory": {
        const v = r.value === null ? "—" : r.unit === "percent" ? `${Math.round(r.value)}%` : formatBytes(r.value, 0);
        return [v, r.status].filter(Boolean).join(" · ");
      }
      case "deployment.ready":
        return fill(s.refReady, { n: r.value ?? 0, of: r.of ?? 0 });
      case "incident.state":
        return [inc.state[r.status] ?? r.status, inc.severity[r.severity] ?? r.severity].filter(Boolean).join(" · ");
    }
  };
}

export function RefsAside({ refs }: { refs: ChatRefs | null }) {
  const { t } = useI18n();
  const s = t.ui.ask.thread;
  const value = useRefValue();
  if (!refs || refs.refs.length === 0) return null;
  return (
    <aside className="th-side">
      <h2 title={s.refsNote}>{s.refs}</h2>
      {refs.refs.map((r) => {
        const href = refHref(r);
        const name = r.kind === "pod" || r.kind === "deployment" ? `${namespaceText(r.namespace, t.ui.services)}/${r.name}` : r.name;
        const body = (
          <>
            <div>
              <span>{r.kind === "service" ? <ServiceName name={r.name} namespace={r.namespace} withEnv small /> : name} · {s.refMetrics[r.metric] ?? r.metric}</span>
              <b>{value(r)}</b>
            </div>
            {r.points.length > 1 && <Sparkline values={r.points} />}
          </>
        );
        const cls = `ref${r.points.length > 1 ? "" : " flat"}`;
        return href ? (
          <UiLink key={`${r.kind}/${r.namespace}/${r.name}`} className={cls} href={href}>
            {body}
          </UiLink>
        ) : (
          <div key={`${r.kind}/${r.namespace}/${r.name}`} className={cls}>
            {body}
          </div>
        );
      })}
    </aside>
  );
}

export function AnswerActions({ actions }: { actions: ChatAction[] }) {
  const { t } = useI18n();
  const s = t.ui.ask.thread;
  const can = useCan();
  const now = useNow(60_000);
  const [scaling, setScaling] = useState<{ namespace: string; name: string } | null>(null);
  if (actions.length === 0) return null;
  return (
    <div className="ans-next">
      <h2>{s.youCan}</h2>
      <div className="row wrap">
        {actions.map((a) => {
          // 事件的按钮带主体与开始时刻（后端给），同名的也分得出是哪一起
          const label = [fill(s.actions[a.code] ?? a.code, { ref: a.target.ref }), a.target.name, shortDateTime(a.target.at, now)].filter(Boolean).join(" · ");
          const key = `${a.code}/${a.target.ref}`;
          if (a.code === "scale") {
            const target = parseResourceRef(a.target.ref);
            if (!target) return null;
            return can("cluster.operate") ? (
              <Btn key={key} small onClick={() => setScaling(target)}>
                {label}
              </Btn>
            ) : (
              <LockedAction key={key} need="cluster.operate">
                {label}
              </LockedAction>
            );
          }
          return (
            <Btn key={key} small variant={a.code === "review_plan" ? "primary" : ""} href={paths.incident(a.target.ref)}>
              {label}
            </Btn>
          );
        })}
      </div>
      {actions.some((a) => a.plansUnread) && <p className="xs mut2">{s.plansUnread}</p>}
      {scaling && <ScaleModal target={scaling} onSubmitted={() => setScaling(null)} onClose={() => setScaling(null)} />}
    </div>
  );
}
