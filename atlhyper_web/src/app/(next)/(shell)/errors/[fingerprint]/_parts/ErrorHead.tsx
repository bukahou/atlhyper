"use client";

/**
 * 页头：错误类型、状态、服务 · 出错的操作 · 状态码，几个去处与「标为已知」；下面是与这一种有关的提示：
 * 同一次失败在上下游的另一种、这一种现在分成了几种、按旧分法记的。
 */
import { ServiceName } from "@/ui/identity/ServiceName";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { ErrorGroupDetail } from "@/api/errors";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { markErrorKnownMutation } from "@/queries/errors";
import { AskButton } from "@/ui/ask/AskButton";
import { setAskDraft } from "@/ui/ask/pending";
import { errorAskDraft, errorStateTone, errorSubline, errorTitle } from "@/ui/errors/format";
import { fill } from "@/lib/format/template";
import { paths, type PathRange } from "@/lib/paths";
import { Btn, Pill, Tag } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { PageHeader } from "@/ui/primitives/layout";
import { LockedAction } from "@/ui/states/Locked";
import { OutsideTag } from "@/ui/services/OutsideTag";

export function ErrorHead({ d, clusterId, keepRange }: { d: ErrorGroupDetail; clusterId: string; keepRange: PathRange }) {
  const { t } = useI18n();
  const s = t.ui.errors;
  const x = s.detail;
  const can = useCan();
  const g = d.group;
  const known = useMutation(markErrorKnownMutation());
  const markKnown = () =>
    known.mutate({ clusterId, fingerprint: g.fingerprint }, { onSuccess: () => toast(x.actions.knownToast), onError: () => toast.error(x.actions.failed) });
  const tone = d.quiet ? "" : errorStateTone(g.state, g.class);
  return (
    <>
      <PageHeader
        className="c12"
        title={
          <span className="row wrap">
            <span className="mono brk">{errorTitle(g, s.table)}</span>
            <Pill tone={tone} pulse={tone === "crit"}>
              {d.quiet ? x.now.quiet : s.states[g.state]}
            </Pill>
            {g.class === "client" && <Tag line>{s.classes.client}</Tag>}
            <OutsideTag outside={d.outside} />
          </span>
        }
        desc={<span className="row wrap"><ServiceName name={g.service} namespace={g.namespace} environment={g.environment} withEnv small /><span>{errorSubline(g, s.table)}</span></span>}
        actions={
          <>
            <Btn small icon="trace" href={paths.traces({ name: g.service, namespace: g.namespace, env: g.environment }, keepRange)}>{x.actions.traces}</Btn>
            <Btn small icon="logs" href={paths.logs({ name: g.service, namespace: g.namespace, env: g.environment }, keepRange)}>{x.actions.logs}</Btn>
            <AskButton onClick={() => setAskDraft(errorAskDraft(g, x.actions.askQ, x.actions.askQNoType, s.table))}>{x.actions.ask}</AskButton>
            {g.known ? (
              <Btn small disabled>{x.actions.isKnown}</Btn>
            ) : can("incident.manage") ? (
              <Btn small onClick={markKnown} disabled={known.isPending}>{x.actions.known}</Btn>
            ) : (
              <LockedAction need="incident.manage">{x.actions.known}</LockedAction>
            )}
          </>
        }
      />
      {g.related.map((r) => (
        <div key={r.fingerprint} className="owner-bar c12">
          <Icon name="err" />
          <span className="grow">{fill(s.related[r.direction] ?? "", { service: r.service })}</span>
          <Btn small href={paths.error(r.fingerprint, keepRange)}>{s.related.open}</Btn>
        </div>
      ))}
      {d.splitInto.length > 0 && (
        <div className="owner-bar c12">
          <Icon name="err" />
          <span className="grow">{fill(x.splitInto[d.splitBy] ?? "", { n: d.splitInto.length })}</span>
          {d.splitInto.map((r) => (
            <Btn key={r.fingerprint} small href={paths.error(r.fingerprint, keepRange)}>
              {fill(x.splitOpen[d.splitBy] ?? "", { namespace: r.namespace, env: r.environment || t.ui.services.env.unlabeled, type: r.errorType })}
            </Btn>
          ))}
        </div>
      )}
      {d.regrouped && (
        <div className="owner-bar c12">
          <Icon name="err" />
          <span className="grow">{x.regrouped}</span>
          <Btn small href={paths.errors({ name: g.service, namespace: g.namespace, env: g.environment }, keepRange)}>{fill(x.regroupedLink, { service: g.service })}</Btn>
        </div>
      )}
    </>
  );
}
