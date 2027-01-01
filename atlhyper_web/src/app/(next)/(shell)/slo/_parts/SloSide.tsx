"use client";

/**
 * 右边：点中的那个网址。由谁处理、成功率与 P95 对目标、还能错几次与照现在多久用完、失败的请求、从外面打开的结果、依据的图。
 * 顶栏选了 90 天时多一行写那一段里的读数，存着的不满时写有多久。没有的就不占地方：没有请求的只有从外面打开那一段。窄屏时从下面滑上来（只在点过之后）。
 */
import { useState } from "react";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import type { DomainSLOListResponseV2, DomainSLOV2 } from "@/types/slo";
import { grouped, msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { ServiceName } from "@/ui/identity/ServiceName";
import { useNow } from "@/ui/hooks/useNow";
import { paths } from "@/lib/paths";
import { Btn, Dot, UiLink } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { availabilityText, targetSpanText } from "@/ui/slo/budget";
import { domainTone } from "@/ui/slo/DomainsTable";
import { outlookText } from "@/ui/slo/outlook";
import { dataSpanText, viewedText } from "@/ui/slo/view-window";
import { LockedAction } from "@/ui/states/Locked";
import { CoverageNotes } from "./CoverageNotes";
import { ProbeConfigModal } from "./ProbeConfigModal";
import { SideEvidence } from "./SideEvidence";
import { SideProbe } from "./SideProbe";
import { SloErrors } from "./SloErrors";
import { TargetModal } from "./TargetModal";

export function SloSide({ page, domain: d, picked, onClose }: { page: DomainSLOListResponseV2; domain: DomainSLOV2; picked: boolean; onClose: () => void }) {
  const { t } = useI18n();
  const s = t.ui.slo;
  const x = s.side;
  const can = useCan();
  // 弹窗放在这一块外面：它自己占一层，里面的弹窗会被顶栏盖住。改的是点开时的那个网址：表重新排过、右边换了别的，也不跟着换
  const [editing, setEditing] = useState<{ what: "target" | "probe"; of: DomainSLOV2 } | null>(null);
  // 打开着的一段换一个网址看时照样开着
  const [failed, setFailed] = useState(false);
  const [evidence, setEvidence] = useState(false);
  const services = d.services.filter((svc) => svc.namespace);
  const measured = d.targetSummary !== null || d.summary !== null;
  const windowName = s.windows[page.window] ?? page.window;
  const note = page.windowNote ? s.windowNote[page.windowNote] : "";
  const delay = t.ui.incidents.chain.delay;
  const now = useNow(60_000);
  const viewed = measured ? viewedText(page, d, s, { ...t.ui.services.units, delay }, now, t.ui.join.sentence) : "";
  return (
    <>
      <aside className={`card mside slo-side${picked ? " picked" : ""}`} aria-label={d.domain}>
        <header>
          <Dot tone={domainTone(d)} />
          <h2>{d.domain}</h2>
          <button type="button" className="icbtn mside-x" aria-label={t.ui.common.close} title={t.ui.common.close} onClick={onClose}>
            <Icon name="x" />
          </button>
        </header>
        {services.length > 0 && (
          <p className="slo-by">
            <span className="mut2">{x.handledBy}</span>
            {services.map((svc) => (
              <UiLink key={svc.serviceKey} href={paths.service(svc.pageNamespace, svc.pageService)}><ServiceName name={svc.serviceName} namespace={svc.namespace} small /></UiLink>
            ))}
          </p>
        )}
        {d.targetSummary && <Readings d={d} />}
        <p className="slo-outlook">{outlookText(d, s, delay)}</p>
        <Notes d={d} />
        {viewed && <p className="sm">{viewed}</p>}
        {measured && <CoverageNotes domain={d} windowName={windowName} />}
        <div className="row wrap">
          {measured && <Btn small onClick={() => setFailed((v) => !v)} expanded={failed}>{x.failed}</Btn>}
          {measured && <Btn small onClick={() => setEvidence((v) => !v)} expanded={evidence}>{x.evidence}</Btn>}
          {d.services.length > 0 && (can("slo.manage") ? <Btn small onClick={() => setEditing({ what: "target", of: d })}>{s.target.edit}</Btn> : <LockedAction need="slo.manage">{s.target.edit}</LockedAction>)}
        </div>
        {measured && !viewed && (failed || evidence) && <p className="xs mut2">{fill(x.evidenceWindow, { window: windowName, note })}</p>}
        {measured && failed && <SloErrors domain={d.domain} window={page.window} />}
        {measured && evidence && <SideEvidence domain={d} window={page.window} />}
        <SideProbe key={d.domain} domain={d} probes={page.probes} onEdit={() => setEditing({ what: "probe", of: d })} />
      </aside>
      {editing?.what === "target" && <TargetModal domain={editing.of} windowOptions={page.windowOptions} onClose={() => setEditing(null)} />}
      {editing?.what === "probe" && <ProbeConfigModal initialHost={editing.of.domain} onClose={() => setEditing(null)} />}
    </>
  );
}

/** 成功率与 P95，各对着自己的目标；没达标的那一项上色 */
function Readings({ d }: { d: DomainSLOV2 }) {
  const { t } = useI18n();
  const s = t.ui.slo;
  const units = t.ui.services.units;
  const m = d.targetSummary;
  if (!m) return null;
  const p95 = msText(m.p95Latency, units);
  return (
    <dl className="slo-now">
      <div>
        <dt>{s.table.availability}</dt>
        <dd className={d.missed.includes("availability") ? "over crit" : undefined}>{availabilityText(m.availability)}</dd>
        <dd>{fill(s.side.target, { value: `${d.target.availability}%` })}</dd>
      </div>
      <div>
        <dt>P95</dt>
        <dd className={d.missed.includes("latency") ? "over warn" : undefined}>{m.p95Estimated ? fill(s.estimated.value, { ms: p95 }) : p95}</dd>
        <dd>{fill(s.side.target, { value: msText(d.target.p95Latency, units) })}</dd>
      </div>
    </dl>
  );
}

/** 读这些数之前要知道的：是哪个服务没达标、失败多半出在谁、数据够不够 */
function Notes({ d }: { d: DomainSLOV2 }) {
  const { t } = useI18n();
  const s = t.ui.slo;
  const x = s.side;
  const target = targetSpanText(d.target.windowDays, s.targetSpan);
  const from = d.errorsFrom;
  const fromPage = d.services.find((svc) => svc.namespace === from?.namespace && svc.serviceName === from?.service);
  return (
    <>
      {d.missedBackends.length > 0 && <p className="sm">{fill(x.missedBackends, { services: d.missedBackends.join(t.ui.join.list) })}</p>}
      {from && fromPage && (
        <p className="slo-by">
          <span>{fill(x.errorsFrom, { pct: from.pct })}</span>
          <UiLink href={paths.service(fromPage.pageNamespace, fromPage.pageService)}><ServiceName name={from.service} namespace={from.namespace} small /></UiLink>
        </p>
      )}
      {d.partialData?.enough && <p className="sm mut2">{fill(x.partial, { data: dataSpanText(d.partialData.spanSeconds, s, t.ui.incidents.chain.delay), target })}</p>}
      {d.lowTraffic && d.outlook.code !== "no_room" && <p className="sm mut2">{fill(x.lowTraffic, { total: grouped(d.targetSummary?.totalRequests ?? 0), target })}</p>}
    </>
  );
}
