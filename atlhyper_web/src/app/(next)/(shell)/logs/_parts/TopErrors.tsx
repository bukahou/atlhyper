"use client";

/**
 * 出现最多的几种错误：日志里的错误条数说不出是什么错，这里先列出来，点一行去那一种的详情，点标题旁去错误页（带着同样的服务、环境与那一段时间）。
 * 与错误页同一份数（只列服务端的），跟着这一页的服务、命名空间、环境筛。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { errorListQuery } from "@/queries/errors";
import { errorStateTone, errorSubline, errorTitle } from "@/ui/errors/format";
import { ServiceName } from "@/ui/identity/ServiceName";
import { grouped } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { uiRangeParams, type UiRange } from "@/ui/hooks/useUiRange";
import { Tag, UiLink } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { paths, type PathRange } from "@/ui/paths";
import { QueryBlock } from "@/ui/states/QueryBlock";

const SHOWN = 3;

export function TopErrors({ clusterId, range, keepRange, service, namespace, env, envGroup }: { clusterId: string; range: UiRange; keepRange: PathRange; service: string; namespace: string; env: string | null; envGroup: string | null }) {
  const { t } = useI18n();
  const s = t.ui.logs.topErrors;
  const e = t.ui.errors;
  const query = useQuery(
    errorListQuery(clusterId, uiRangeParams(range), { class: "server", ...(service ? { service, ...(namespace ? { namespace } : {}) } : {}), ...(env !== null ? { env } : {}), envGroup: envGroup ?? "" }, envGroup !== null),
  );
  const all = paths.errors(service ? { name: service, namespace: namespace || undefined, env } : undefined, { ...keepRange, class: "server" });
  const kinds = query.data?.summary.kinds ?? 0;
  return (
    <Card title={s.title} aside={<UiLink href={all}>{kinds > SHOWN ? fill(s.all, { n: kinds }) : s.open} →</UiLink>} className="c12">
      <QueryBlock signal="traces" query={query} range={range} requireCluster isEmpty={(l) => l.items.length === 0} empty={s.empty} skeletonLines={SHOWN}>
        {(l) => (
          <Table
            label={s.title}
            dense
            columns={[
              { key: "error", header: e.table.colError, width: "minmax(220px,2.4fr)", wrap: true },
              { key: "service", header: e.table.colService, width: "minmax(90px,0.8fr)" },
              { key: "count", header: e.table.colCount, width: "110px", align: "right" },
              { key: "state", header: "", width: "76px", align: "right" },
            ]}
            rows={l.items.slice(0, SHOWN).map((it) => ({
              key: it.fingerprint,
              href: paths.error(it.fingerprint, keepRange),
              cells: {
                error: (
                  <span className="two">
                    <b className="mono">{errorTitle(it, e.table)}</b>
                    <small className="clamp2">{errorSubline(it, e.table, it.sampleMessage)}</small>
                  </span>
                ),
                service: <ServiceName name={it.service} namespace={it.namespace} environment={it.environment} small />,
                count: <span className="num">{fill(e.table.count, { n: grouped(it.count) })}</span>,
                state: <Tag tone={errorStateTone(it.state, it.class)}>{e.states[it.state]}</Tag>,
              },
            }))}
          />
        )}
      </QueryBlock>
    </Card>
  );
}
