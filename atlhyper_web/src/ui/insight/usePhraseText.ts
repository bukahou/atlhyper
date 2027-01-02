"use client";

/**
 * 后端给的一句（代码 + 参数）→ 当前语言的文字：参数里的代码换成显示名、数换成显示写法，再按 t.ui.insight.codes 的模板拼。
 * 只做展示映射，不做判断。每页那句结论与总览简报共用。
 */
import { objectName } from "@/lib/incident/object-name";
import type { InsightPhrase } from "@/api/insight";
import { useI18n } from "@/i18n/context";
import { compactNumber, formatBytes, grouped, msText, percentText, rpsText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { shortDateTime, windowText } from "@/lib/format/time";
import { delayLabel } from "@/lib/incident/format";

type Params = Record<string, string | number>;

export function usePhraseText(): (p: InsightPhrase) => string {
  const { t } = useI18n();
  const ti = t.ui.insight;
  return (p) => {
    const params = { ...(p.params as Params) };
    // 说的是哪一起的主体：没有名字的那一种（全集群的错误日志）按类型写
    if (typeof params.subject === "string" && typeof params.subjectType === "string") params.subject = objectName(params.subjectType, params.subject, t.ui.what);
    if (typeof params.part === "string") params.part = ti.parts[params.part] ?? params.part;
    // 温度探头：自己标了名字的后面写芯片名
    if (typeof params.probe === "string") params.sensor = params.probe ? params.probe + fill(t.ui.join.paren, { text: params.device }) : params.device;
    if (typeof params.issue === "string") params.issue = ti.issues[params.issue] ?? params.issue;
    if (typeof params.status === "string") params.status = t.ui.services.status[params.status] ?? params.status;
    // 资源的状态：state 是各类自己的代码，按资源清单的状态文字
    if (typeof params.state === "string" && typeof params.kind === "string") params.state = t.ui.resources.status[params.kind]?.[params.state] ?? params.state;
    if (typeof params.signal === "string") params.signal = (t.aiops.detail.signalPhrase as Record<string, string>)[params.signal] ?? params.signal;
    if (typeof params.middlewareStatus === "string") params.middlewareStatus = t.ui.middleware.status[params.middlewareStatus] ?? params.middlewareStatus;
    // 连接池没报名字；AI 应用的用途键与出错原因代码 → 显示名
    if (params.pool === "") params.pool = t.ui.services.runtime.pools.unnamed;
    if (typeof params.useKey === "string") params.useKey = (t.ui.aiApps.kinds as Record<string, string>)[params.useKey] ?? params.useKey;
    if (typeof params.reasonCode === "string") params.reasonCode = (t.ui.aiApps.reasons as Record<string, string>)[params.reasonCode] ?? params.reasonCode;
    // 故障链证据：探测失败的类别、剖析的种类 → 显示名
    if (typeof params.errorType === "string") params.errorType = (t.ui.slo.probes.errors as Record<string, string>)[params.errorType] ?? params.errorType;
    if (typeof params.profileKind === "string") params.profileKind = t.ui.profiles.kindShort[params.profileKind] ?? params.profileKind;
    // 集群底层的哪一项：四行之一，或丢包
    if (typeof params.platformRow === "string") params.platformRow = params.platformRow === "drops" ? t.ui.platform.drops : ((t.ui.platform.rows as Record<string, string>)[params.platformRow] ?? params.platformRow);
    // 抓剖析的理由：CPU 按上限还是申请比
    if (typeof params.cpuOf === "string") params.cpuOf = ti.cpuOf[params.cpuOf] ?? params.cpuOf;
    // 总览「值得看一眼」：节点的哪一项用量
    if (typeof params.nodeMetric === "string") params.nodeMetric = ti.nodeMetrics[params.nodeMetric] ?? params.nodeMetric;
    // 依赖的调用方：后端给显示名与环境，带环境时按「名字（环境）」的说法
    if (typeof params.viaEnv === "string") {
      if (params.viaEnv && typeof params.via === "string") params.via = fill(t.aiops.grouping.nameWithEnv, { name: params.via, env: params.viaEnv });
      delete params.viaEnv;
    }
    // 时刻：at / …At 是 RFC 3339，按设备时区写短格式
    for (const [k, v] of Object.entries(params)) {
      if (typeof v === "string" && (k === "at" || k.endsWith("At"))) params[k] = shortDateTime(v, new Date());
    }
    // 句子说的那段时间（后端给秒数；各入口的目标窗口不一样时给 mixed）
    if (typeof params.span === "number") params.span = windowText(params.span, ti.span);
    else if (params.span === "mixed") params.span = ti.spanMixed;
    // 数的显示写法：…Ms 是毫秒、rps 是每秒请求数、…pct / …Pct 是百分比、…Seconds 是一段时长、…Bytes 是字节数，其余整数是个数（带千分位）
    for (const [k, v] of Object.entries(params)) {
      if (typeof v !== "number") continue;
      if (k.endsWith("Ms")) params[k] = msText(v, t.ui.services.units);
      else if (k.endsWith("Bytes")) params[k] = formatBytes(v, 1);
      else if (k === "tokens" || k.endsWith("Tokens")) params[k] = compactNumber(v);
      else if (k.endsWith("Seconds")) params[k] = delayLabel(v, t.ui.incidents.chain.delay);
      else if (k === "rps") params[k] = rpsText(v, t.ui.services.units.perSec);
      else if (k === "pct" || k.endsWith("Pct")) params[k] = percentText(v);
      else if (Number.isInteger(v)) params[k] = grouped(v);
    }
    return fill(ti.codes[p.code], params);
  };
}
