"use client";

/**
 * 故障链选中那一环的证据：一句判断（为什么说是它 / 为什么排除它），下面几节原始证据（一条条，或名称 → 值）。
 * 都是后端给的代码与数，这里只管写法；没有权限的节后端已裁掉内容（locked），这里画锁。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useCan } from "@/hooks/useCan";
import { PodLogsModal } from "@/ui/resources/ops/PodOps";
import { ErrorGroupEvidence } from "./ErrorGroupEvidence";
import { ServiceTraceEvidence } from "./ServiceTraceEvidence";
import { Locked, LockedAction } from "@/ui/states/Locked";
import type { EvidenceRow } from "@/api/aiops";
import type { Permission } from "@/types/auth";
import { useI18n } from "@/i18n/context";
import { laneEvidenceQuery } from "@/queries/aiops";
import { formatBytes } from "@/lib/format";
import { msText, rpsText } from "@/ui/format/number";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { fill } from "@/ui/format/template";
import { Btn, Dot } from "@/ui/primitives/basic";
import { QueryBlock } from "@/ui/states/QueryBlock";

const tone = (t: string) => (t === "warn" || t === "crit" ? t : "");

/** 事件详情页上调查卡的锚点（证据栏提到调查时链过去） */
export const INVESTIGATION_ANCHOR = "incident-investigation";

export function EvidencePanel({ incidentId, lane, name, kind, namespace, present, window }: {
  incidentId: string;
  lane: string;
  name: string;
  kind: string;
  namespace: string;
  /** 对象还在集群里（后端按快照判）；删掉的 Pod 不给看日志 */
  present: boolean;
  window: { from: string; to: string };
}) {
  const { t } = useI18n();
  const e = t.ui.incidents.evidence;
  const can = useCan();
  const [logsOpen, setLogsOpen] = useState(false);
  const text = usePhraseText();
  const query = useQuery(laneEvidenceQuery(incidentId, lane));
  const value = (r: EvidenceRow) => {
    if (r.value === null) return r.text;
    switch (r.unit) {
      case "ms":
        return msText(r.value, t.ui.services.units);
      case "rps":
        return rpsText(r.value, t.ui.services.units.perSec);
      case "percent":
        return `${r.value.toFixed(2)}%`;
      case "bytes":
        return formatBytes(r.value, 1);
      case "count":
        return String(Math.round(r.value));
      default:
        return String(r.value);
    }
  };
  return (
    <div className="evidence">
      <div className="evidence-hd">
        <b className="mono">{name}</b>
        <span>{e.title}</span>
      </div>
      <QueryBlock query={query}>
        {(x) => (
          <>
            {x.why && (
              <p className={`evidence-why ${tone(x.why.tone)}`}>
                <Dot tone={tone(x.why.tone)} />
                {text(x.why.phrase)}
              </p>
            )}
            {/* 把握不够的调查结论不当「为什么」（门槛随数据下发），只提一句去调查卡里看 */}
            {x.investigationHeld && (
              <p className="mut2 sm">
                {fill(e.investigationHeld, { pct: x.investigationHeld.pct, min: x.investigationHeld.minPct })} <a href={`#${INVESTIGATION_ANCHOR}`}>{e.investigationLink}</a>
              </p>
            )}
            {x.sections.length === 0 && <div className="empty">{e.empty}</div>}
            <div className="evidence-grid">
              {x.sections.map((s, i) => (
                <section key={i}>
                  <h3>{text(s.title)}</h3>
                  {s.locked ? (
                    // 后端已裁掉内容：只给标题与要的权限
                    <Locked need={s.permission as Permission} />
                  ) : s.kind === "list" ? (
                    <ul>
                      {s.items.map((it, j) => (
                        <li key={j}>
                          <Dot tone={tone(it.tone)} />
                          <span>
                            {text(it.text)}
                            {/* K8s 事件最近一次的消息（后端单独给）：一行放不下截断，悬停看全文 */}
                            {it.message && <small className="mono clip" title={it.message}>{it.message}</small>}
                            {it.sub && <small>{text(it.sub)}</small>}
                            {/* 快照里已经没有、取自事件进行期间记下的（后端标） */}
                            {it.recorded && <small className="mut2">{e.recorded}</small>}
                          </span>
                        </li>
                      ))}
                    </ul>
                  ) : (
                    <dl>
                      {s.rows.map((r, j) => (
                        <div key={j}>
                          <dt>
                            {tone(r.tone) && <Dot tone={tone(r.tone)} />}
                            {text(r.label)}
                          </dt>
                          <dd className="num">{value(r)}</dd>
                        </div>
                      ))}
                    </dl>
                  )}
                </section>
              ))}
              {/* 链路证据看什么由后端按事件来源定：条件盯的是一种错误时看那一种错误，其余看最慢的请求 */}
              {kind === "service" && x.traceFocus === "error_group" && <ErrorGroupEvidence fingerprint={x.errorGroup} from={window.from} to={window.to} />}
              {kind === "service" && x.traceFocus !== "error_group" && <ServiceTraceEvidence service={name} from={window.from} to={window.to} />}
              {kind === "pod" && namespace && present && (
                // 容器日志要 pod.logs.read，经已有的带审计的日志接口按需取（不随证据一起取、不落库）
                <section>
                  <h3>{e.logs.title}</h3>
                  {can("pod.logs.read") ? (
                    <Btn small onClick={() => setLogsOpen(true)}>{e.logs.open}</Btn>
                  ) : (
                    <LockedAction need="pod.logs.read">{e.logs.open}</LockedAction>
                  )}
                </section>
              )}
            </div>
            {logsOpen && <PodLogsModal target={{ namespace, name }} onClose={() => setLogsOpen(false)} />}
          </>
        )}
      </QueryBlock>
    </div>
  );
}
