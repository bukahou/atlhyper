"use client";

/**
 * 故障链服务一环的链路证据（挂在这起事件上的那一种错误）：这种错误在时间轴里每个时段出现几次、样例请求（根请求、调的是谁、状态码、时刻）。
 * 与错误详情页同一个接口（次数是形状级数据，访客也看得到；样例要 traces.read，没有时后端不给、这里画锁）。
 */
import { useQuery } from "@tanstack/react-query";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { errorDetailQuery } from "@/queries/errors";
import { StackedBars } from "@/ui/charts/StackedBars";
import { bucketTimes } from "@/ui/errors/format";
import { grouped, msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Dot, UiLink } from "@/ui/primitives/basic";
import { paths } from "@/ui/paths";
import { Locked } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function ErrorGroupEvidence({ fingerprint, from, to }: { fingerprint: string; from: string; to: string }) {
  const { t } = useI18n();
  const e = t.ui.incidents.evidence.errorGroup;
  const x = t.ui.errors.detail;
  const now = useNow(60_000);
  const { clusterId } = useCurrentCluster();
  const query = useQuery(errorDetailQuery(clusterId, fingerprint, { startTime: from, endTime: to }));
  // 按旧分法记的一种：这段时间查不到不是「0 次」，两块都写明并指到这个服务现在的错误
  if (query.data?.regrouped) {
    const service = query.data.group.service;
    return (
      <section>
        <h3>{e.countTitle}</h3>
        <div className="empty">
          {e.regrouped} <UiLink href={paths.errors(service)}>{fill(e.regroupedLink, { service })}</UiLink>
        </div>
      </section>
    );
  }
  return (
    <>
      <section>
        <h3>{e.countTitle}</h3>
        <QueryBlock query={query} requireCluster>
          {(d) => (
            <>
              <StackedBars
                points={d.group.series.map((n) => ({ n }))}
                times={bucketTimes(d.from, d.stepSeconds, d.group.series.length)}
                layers={[{ key: "n", label: e.countTitle, color: "var(--crit)" }]}
                label={e.countTitle}
                empty={x.chart.empty}
                format={(v) => fill(e.countUnit, { n: grouped(v) })}
              />
              <small>
                <UiLink href={paths.error(fingerprint, { from, to })}>{fill(e.total, { n: grouped(d.group.count) })}</UiLink>
              </small>
            </>
          )}
        </QueryBlock>
      </section>
      <section>
        <h3>{e.samplesTitle}</h3>
        <QueryBlock query={query} requireCluster>
          {(d) =>
            d.locks.content ? (
              <Locked need="traces.read" />
            ) : d.samples.length === 0 ? (
              <div className="empty">{x.samples.empty}</div>
            ) : (
              <ul>
                {d.samples.slice(0, 3).map((sm) => (
                  <li key={`${sm.traceId}/${sm.spanId}`}>
                    <Dot tone="crit" />
                    <span>
                      <UiLink href={paths.trace(sm.traceId)}>
                        {sm.rootOperation ? fill(x.samples.root, { operation: sm.rootOperation, service: sm.rootService }) : d.group.operation}
                      </UiLink>
                      <small>
                        {[
                          sm.peer && fill(x.samples.peer, { peer: sm.peer }),
                          sm.statusCode > 0 && fill(x.samples.status, { code: sm.statusCode }),
                          fill(x.samples.duration, { at: shortDateTime(sm.at, now), ms: msText(sm.durationMs, t.ui.services.units) }),
                        ]
                          .filter(Boolean)
                          .join(" · ")}
                      </small>
                    </span>
                  </li>
                ))}
              </ul>
            )
          }
        </QueryBlock>
      </section>
    </>
  );
}
