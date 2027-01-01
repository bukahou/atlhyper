"use client";

/**
 * 一个 K8s 对象的详情抽屉：名字与状态、顶上那句结论、操作按钮（有的类型才有）、各类自己的块（有详情接口的类；
 * 其余类先用清单里这一行的各列）、最近的变更（C5）、这个对象的 K8s 事件。
 * 清单里已经没有这个对象时照样打开，说它已经不在了（地址可能是别处链过来的）。
 */
import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import type { EventLog } from "@/types/cluster";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { insightQuery } from "@/queries/insight";
import { InsightLine } from "@/ui/insight/InsightLine";
import { resourceEventsQuery } from "@/queries/cluster";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import type { Tone } from "@/types/tone";
import { Dot } from "@/ui/primitives/basic";
import { Drawer } from "@/ui/overlays/Drawer";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { ConfigContent } from "./ConfigContent";
import { RecentChanges } from "./RecentChanges";
import { ResourceActions } from "./ops/ResourceActions";
import { hasDetail } from "@/queries/resource-detail";
import { KindDetail } from "./detail/KindDetail";

export interface DrawerTarget {
  kind: string;
  namespace: string;
  name: string;
}

const SEVERITY_TONE: Record<string, Tone> = { critical: "crit", error: "crit", warning: "warn", info: "" };

export function ResourceDrawer({ target, status, basics, onCommand, onClose }: { target: DrawerTarget; status?: ReactNode; basics: [string, ReactNode][] | null; onCommand: (commandId: string) => void; onClose: () => void }) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const kindName = s.kinds[target.kind] ?? target.kind;
  return (
    <Drawer label={`${kindName} ${target.name}`} onClose={onClose}>
      <div>
        <div className="row wrap">
          <h1 className="mono">{target.name}</h1>
          {status}
        </div>
        <p className="sm mut2" style={{ marginTop: 6 }}>
          {kindName}
          {target.namespace && ` · ${target.namespace}`}
        </p>
      </div>
      {basics && <ResourceInsight target={target} />}
      {basics && <ResourceActions kind={target.kind} target={target} onSubmitted={onCommand} />}
      {hasDetail(target.kind) ? (
        // 有详情接口的类：各类自己的块（不在快照里时由它说明）
        <KindDetail kind={target.kind} target={target} />
      ) : (
        <div>
          <h2>{s.drawer.basics}</h2>
          {basics ? (
            <dl className="kv">
              {basics.map(([label, value]) => (
                <div key={label} style={{ display: "contents" }}>
                  <dt>{label}</dt>
                  <dd>{value}</dd>
                </div>
              ))}
            </dl>
          ) : (
            <p className="sm mut2">{s.drawer.gone}</p>
          )}
        </div>
      )}
      {basics && (target.kind === "configmap" || target.kind === "secret") && <ConfigContent kind={target.kind} target={target} />}
      <RecentChanges entity={objectEntity(target)} />
      <ObjectEvents target={target} />
    </Drawer>
  );
}

/** 抽屉里的对象自己的实体键：它本身就是 K8s 对象，命名空间就是它所在的；集群级对象记作 _cluster */
function objectEntity(target: DrawerTarget): string {
  return `${target.namespace || "_cluster"}/${target.kind}/${target.name}`;
}

function ObjectEvents({ target }: { target: DrawerTarget }) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const now = useNow(60_000);
  const { clusterId } = useCurrentCluster();
  const query = useQuery(resourceEventsQuery(clusterId, { kind: target.kind, namespace: target.namespace || undefined, name: target.name }));
  return (
    <div>
      <h2>{s.drawer.events}</h2>
      <QueryBlock query={query} requireCluster isEmpty={(d: EventLog[]) => d.length === 0} empty={s.drawer.noEvents}>
        {(d: EventLog[]) => (
          <ol className="tl">
            {d.map((e, i) => (
              <li key={`${e.reason}-${e.eventTime}-${i}`}>
                <time>{shortDateTime(e.eventTime, now)}</time>
                <Dot tone={SEVERITY_TONE[e.severity] ?? ""} />
                <span>
                  {/* 原因写成话（与 K8s 事件页签同一份），没列到的显示原值；悬停看原值 */}
                  <b className={s.eventReason[e.reason] ? undefined : "mono"} title={e.reason}>{s.eventReason[e.reason] ?? e.reason}</b> {e.message}
                  {e.count > 1 && <em className="mut2"> × {e.count}</em>}
                </span>
              </li>
            ))}
          </ol>
        )}
      </QueryBlock>
    </div>
  );
}

/** 顶上那句（规则生成，key = kind:namespace/name） */
function ResourceInsight({ target }: { target: DrawerTarget }) {
  const { clusterId } = useCurrentCluster();
  const key = `${target.kind}:${target.namespace ? `${target.namespace}/` : ""}${target.name}`;
  const query = useQuery(insightQuery("resource", clusterId, key));
  return <InsightLine query={query} className="" />;
}
