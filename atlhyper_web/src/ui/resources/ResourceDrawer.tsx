"use client";

/**
 * 一个 K8s 对象的详情抽屉：名字与状态、顶上那句结论、操作按钮（有的类型才有）、基本信息（就是清单里这一行的各列）、最近的变更（C5）、这个对象的 K8s 事件。
 * 清单里已经没有这个对象时照样打开，说它已经不在了（地址可能是别处链过来的）。
 */
import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import type { EventLog } from "@/types/cluster";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { changesQuery } from "@/queries/changes";
import { insightQuery } from "@/queries/insight";
import { InsightLine } from "@/ui/insight/InsightLine";
import { resourceEventsQuery } from "@/queries/cluster";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Dot, type Tone } from "@/ui/primitives/basic";
import { Drawer } from "@/ui/overlays/Drawer";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { changeText } from "./change-text";
import { ConfigContent } from "./ConfigContent";
import { ResourceActions } from "./ops/ResourceActions";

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
      {basics && (target.kind === "configmap" || target.kind === "secret") && <ConfigContent kind={target.kind} target={target} />}
      <RecentChanges target={target} />
      <ObjectEvents target={target} />
    </Drawer>
  );
}

function RecentChanges({ target }: { target: DrawerTarget }) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const now = useNow(60_000);
  const { clusterId } = useCurrentCluster();
  const entity = `${target.namespace || "_cluster"}/${target.kind}/${target.name}`;
  const query = useQuery(changesQuery(clusterId, { entity, limit: 20 }));
  return (
    <div>
      <h2>{s.drawer.changes}</h2>
      <QueryBlock query={query} requireCluster isEmpty={(d) => d.items.length === 0} empty={s.drawer.noChanges}>
        {(d) => (
          <div>
            {d.items.map((c) => {
              const text = changeText(c, s);
              return (
                <div key={c.id} className="inc done">
                  <Dot tone="" />
                  <b>
                    {shortDateTime(c.at, now)} · {text.title}
                  </b>
                  {text.sub.length > 0 && <span>{text.sub.join("；")}</span>}
                </div>
              );
            })}
          </div>
        )}
      </QueryBlock>
    </div>
  );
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
                  <b className="mono">{e.reason}</b> {e.message}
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
