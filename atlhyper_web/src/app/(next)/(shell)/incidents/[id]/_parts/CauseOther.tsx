"use client";

/** 「为什么」的另外两种：计划内的说为什么断、怎么处理；没有权限看结论的只说查清没有、要什么权限 */
import type { IncidentDetail } from "@/api/aiops";
import { useCan } from "@/hooks/useCan";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useI18n } from "@/i18n/context";
import { expectedNotice } from "@/lib/incident/expected";
import { shortDateTime } from "@/ui/format/time";
import { paths } from "@/ui/paths";
import { Btn } from "@/ui/primitives/basic";
import { useLockText } from "@/ui/hooks/useLockText";
import { useLoginHref } from "@/ui/hooks/useLoginHref";
import { AccessPending } from "@/ui/states/Connection";
import { StartInvestigation } from "./PendingBody";
import { MomentLine } from "./MomentLine";

/** 计划内：为什么断、怎么处理、来龙去脉；是维护时段、看的人能管通知设置时可以去看那一条 */
export function Planned({ x, now }: { x: IncidentDetail; now: Date }) {
  const { t } = useI18n();
  const m = t.ui.incidentPage.main;
  const can = useCan();
  const notice = expectedNotice(x, t.ui.expected, (iso) => shortDateTime(iso, now), now);
  const windowId = x.expected?.windowId;
  return (
    <div className="if-cause planned">
      <h2>{m.planned}</h2>
      {notice && (
        <dl className="if-why">
          <dt>{m.why}</dt>
          <dd>{notice.text}</dd>
          {x.expectedRelease?.to && (
            <>
              <dt>{t.ui.incidentPage.side.release}</dt>
              <dd className="sub mono">{`${x.expectedRelease.from || "—"} → ${x.expectedRelease.to}`}</dd>
            </>
          )}
          <dt>{m.how}</dt>
          <dd className="sub">{notice.rule}</dd>
        </dl>
      )}
      {(windowId != null || can("ai.analyze")) && (
        <span className="row wrap">
          {windowId != null && <Btn small href={paths.maintenanceWindow(windowId)}>{t.ui.expected.viewWindow}</Btn>}
          {can("ai.analyze") && <StartInvestigation id={x.id} label={t.ui.incidents.investigation.start} />}
        </span>
      )}
      <MomentLine moments={x.moments} planned now={now} />
    </div>
  );
}

/** 没有权限：一处说清，不在每张卡上各锁一次 */
export function LockedCause({ x, now }: { x: IncidentDetail; now: Date }) {
  const { t } = useI18n();
  const c = t.ui.incidentPage.locked;
  const lock = useLockText("ai.analyze", "see");
  const ready = useSessionReady();
  const login = useLoginHref();
  if (!ready) return <AccessPending />;
  return (
    <div className="if-cause">
      <h2>{c.title[x.investigationState ?? "none"]}</h2>
      <p className="mut">{c.body}</p>
      <p className="mut2 sm">{`${lock.title}${c.sep}${lock.hint}`}</p>
      {!lock.loggedIn && <span><Btn small href={login}>{t.ui.common.login}</Btn></span>}
      <MomentLine moments={x.moments} planned={false} now={now} />
    </div>
  );
}
