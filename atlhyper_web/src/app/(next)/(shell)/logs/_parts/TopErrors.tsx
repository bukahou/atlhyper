"use client";

/** 这段时间出现最多的一种错误，一行、点进去是它；没有错误时不出现，没取到时照实说 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { errorListQuery } from "@/queries/errors";
import { errorTitle } from "@/ui/errors/format";
import { grouped } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { uiRangeParams, type UiRange } from "@/ui/hooks/useUiRange";
import { ServiceName } from "@/ui/identity/ServiceName";
import { paths, type PathRange } from "@/lib/paths";
import { Dot, UiLink } from "@/ui/primitives/basic";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { useNoTelemetry } from "@/ui/states/NoTelemetry";
import { notFetched } from "@/lib/view-error";

export function TopErrors({ clusterId, range, keepRange, service, namespace, env, envGroup }: { clusterId: string; range: UiRange; keepRange: PathRange; service: string; namespace: string; env: string | null; envGroup: string | null }) {
  const { t } = useI18n();
  const s = t.ui.logs.topErrors;
  const e = t.ui.errors;
  const query = useQuery(
    errorListQuery(clusterId, uiRangeParams(range), { class: "server", ...(service ? { service, ...(namespace ? { namespace } : {}) } : {}), ...(env !== null ? { env } : {}), envGroup: envGroup ?? "" }, envGroup !== null),
  );
  const all = paths.errors(service ? { name: service, namespace: namespace || undefined, env } : undefined, { ...keepRange, class: "server" });
  const kinds = query.data?.summary.kinds ?? 0;
  const top = query.data?.items[0];
  const noTelemetry = useNoTelemetry();
  if (!top) return !noTelemetry && notFetched(query) ? <p className="c12 sm"><LoadFailed query={query} line what={s.failed} /></p> : null;
  return (
    <p className="c12 log-top">
      <Dot tone="crit" />
      <span>{s.title}</span>
      <UiLink href={paths.error(top.fingerprint, keepRange)}>
        <ServiceName name={top.service} namespace={top.namespace} environment={top.environment} small />
        <b className="mono">{errorTitle(top, e.table)}</b>
        <span>{fill(e.table.count, { n: grouped(top.count) })}</span>
      </UiLink>
      {kinds > 1 && <UiLink className="ed-link" href={all}>{fill(s.all, { n: kinds })} →</UiLink>}
    </p>
  );
}
