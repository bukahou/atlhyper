"use client";

/**
 * 故障链服务一环的链路证据：画哪几块由后端定（lib/incident/lane-focus）。认出了错误就画那一种，并写还有几种、去哪看；
 * 没认出来画失败的请求；时延异常（或没有别的可看）画最慢的请求。
 */
import type { LaneEvidence } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { laneFocus } from "@/lib/incident/lane-focus";
import { fill } from "@/ui/format/template";
import { UiLink } from "@/ui/primitives/basic";
import { paths } from "@/ui/paths";
import { ErrorGroupEvidence } from "./ErrorGroupEvidence";
import { FailedRequestEvidence } from "./FailedRequestEvidence";
import { ServiceTraceEvidence } from "./ServiceTraceEvidence";

export function ServiceLaneFocus({ evidence, name, namespace, window }: {
  evidence: LaneEvidence;
  name: string;
  namespace: string;
  window: { from: string; to: string };
}) {
  const { t } = useI18n();
  const e = t.ui.incidents.evidence.errorGroup;
  const focus = laneFocus(evidence);
  // 链路里的服务名（与 K8s Service 不同名时后端按落点认出）；认不出时后端给的就是这一环自己的名字
  const service = evidence.tracedService ?? { service: name, namespace, environment: null };
  const { from, to } = window;
  return (
    <>
      {focus.errorGroup && <ErrorGroupEvidence fingerprint={focus.errorGroup} from={from} to={to} />}
      {focus.errorGroup && focus.otherErrors !== 0 && (
        <section>
          <small>
            <UiLink href={paths.errors(service.service, { from, to, namespace: service.namespace || undefined })}>
              {focus.otherErrors === null ? e.othersUnread : fill(e.others, { n: focus.otherErrors })}
            </UiLink>
          </small>
        </section>
      )}
      {focus.failedRequests && <FailedRequestEvidence service={service} reason={focus.failedRequests} from={from} to={to} />}
      {focus.slowRequests && <ServiceTraceEvidence service={service.service} from={from} to={to} />}
    </>
  );
}
