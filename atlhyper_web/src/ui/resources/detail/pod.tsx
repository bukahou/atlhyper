"use client";

/**
 * Pod 抽屉自己的块：属于谁、节点与地址、CPU 与内存曲线（顶栏的时间范围）、各容器（状态、上次退出、申请与上限、健康检查）、环境变量。
 * 环境变量的字面值由后端按权限裁剪（没权限时 valueHidden），这里只照着显示。
 */
import { useQuery } from "@tanstack/react-query";
import type { PodSeriesMetric } from "@/api/pod-series";
import type { PodDetail } from "@/api/resource-detail";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { podSeriesQuery } from "@/queries/pod-series";
import { PodSeriesCard } from "@/ui/charts/PodSeriesCard";
import { useUiRange } from "@/ui/hooks/useUiRange";
import { windowRangeOf } from "@/ui/hooks/windowRange";
import { fill } from "@/ui/format/template";
import { shortDateTime, spanText } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { MeterValue, UiLink, type Tone } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { paths } from "@/ui/paths";
import { ContainerCard, Kv, mono, OwnerLine, Section } from "./blocks";
import { NeedText } from "@/ui/states/Locked";

const STATE_TONE: Record<string, Tone> = { running: "ok", waiting: "warn", terminated: "crit" };

export function PodBody({ x }: { x: PodDetail }) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const d = s.detail;
  const now = useNow(60_000);
  const mem = x.usage.memoryLimitPct;
  // 容器的等待 / 退出原因按同一份说法（pod-reasons）写成话，没列到的显示原值
  const reason = (raw: string) => t.ui.infra.node.pods.reasons[raw] ?? raw;
  return (
    <>
      {x.owner && <OwnerLine owner={x.owner} text={d.belongsTo} />}
      <Section title={s.drawer.basics}>
        <Kv
          rows={[
            [d.node, x.node ? <UiLink className="mono" href={paths.node(x.node)}>{x.node}</UiLink> : null],
            [d.podIP, x.podIP ? mono(x.podIP) : null],
            [d.age, spanText((now.getTime() - Date.parse(x.createdAt)) / 1000, t.ui.time.span)],
            [d.restarts, x.restarts > 0 ? <span className="hot">{fill(d.restartsN, { n: x.restarts })}</span> : d.noRestart],
            [d.qos, x.qosClass ? (d.qosText[x.qosClass] ?? x.qosClass) : null],
            [d.memory, mem !== null ? <MeterValue value={mem} tone={mem >= 90 ? "crit" : mem >= 75 ? "warn" : ""}>{Math.round(mem)}%</MeterValue> : null],
          ]}
        />
      </Section>
      <Section title={t.ui.podSeries.drawerTitle}>
        <div className="col">
          <PodResourceChart namespace={x.namespace} name={x.name} metric="cpu" />
          <PodResourceChart namespace={x.namespace} name={x.name} metric="memory" />
        </div>
      </Section>
      <Section title={d.containers}>
        {x.containers.map((c) => (
          <ContainerCard
            key={c.name}
            c={c}
            tone={STATE_TONE[c.state] ?? ""}
            extra={[
              [s.cols.status, `${d.state[c.state] ?? c.state}${c.stateReason ? ` · ${reason(c.stateReason)}` : ""}`],
              [d.restarts, c.restarts > 0 ? fill(d.restartsN, { n: c.restarts }) : d.noRestart],
              [d.lastExit, c.lastTermination ? `${reason(c.lastTermination.reason)}${c.lastTermination.at ? ` · ${shortDateTime(c.lastTermination.at, now)}` : ""}` : null],
            ]}
          />
        ))}
      </Section>
      <Section title={d.envs}>
        {x.containers.every((c) => c.envs.length === 0) ? (
          <p className="sm mut2">{d.noEnvs}</p>
        ) : (
          x.containers
            .filter((c) => c.envs.length > 0)
            .map((c) => (
              <Kv
                key={c.name}
                rows={c.envs.map((e) => [
                  e.name,
                  e.valueFrom ? (
                    <span className="mut2">{fill(d.envFrom, { ref: e.valueFrom })}</span>
                  ) : e.valueHidden ? (
                    <span className="mut2">
                      <Icon name="lock" /> <NeedText need="workload.env.read" text={d.envHidden} />
                    </span>
                  ) : (
                    mono(e.value ?? "")
                  ),
                ])}
              />
            ))
        )}
      </Section>
    </>
  );
}

function PodResourceChart({ namespace, name, metric }: { namespace: string; name: string; metric: PodSeriesMetric }) {
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const query = useQuery(podSeriesQuery(clusterId, namespace, name, metric, windowRangeOf(range)));
  return <PodSeriesCard query={query} metric={metric} scope="pod" className="" />;
}
