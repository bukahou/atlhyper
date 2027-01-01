/**
 * 错误详情页的文案套用：结论的种类、归纳、层数都由后端给（ErrorGroupDetail / ErrorCodeView），这里只按码取说法、按设备时区写时刻。
 */
import type { ErrorCodeView } from "@/api/code";
import type { ErrorDimension, ErrorGroupDetail } from "@/api/errors";
import type { errorsZh } from "@/i18n/locales/ui-errors-zh";
import { fill } from "@/lib/format/template";
import { rangeText, shortDateTime, spanText } from "@/lib/format/time";
import type { Tone } from "@/ui/primitives/basic";

type Words = typeof errorsZh.detail;
type SpanWords = { minutes: string; hours: string; days: string };
type Codes = Record<string, string>;
type Episode = NonNullable<ErrorGroupDetail["recurrence"]["current"]>;
type CallPath = ErrorCodeView["callPath"];

/** 主卡的结论一句：前两个字单独一种颜色（新引入标黄），后面是依据 */
export function headlineView(v: ErrorCodeView, w: { main: Words["main"]; reasons: Codes; span: SpanWords }, now: Date): { lead: string; rest: string; warn: boolean } {
  const { kind, unchangedSeconds } = v.headline;
  const lead = w.main.lead[kind];
  switch (kind) {
    case "introduced":
      return { lead, warn: true, rest: fill(w.main.introduced, { at: shortDateTime(v.origin.liveSince?.at, now), gap: spanText(v.origin.gapSeconds ?? 0, w.span) }) };
    case "introduced_late":
      return { lead, warn: false, rest: fill(w.main.introducedLate, { at: shortDateTime(v.origin.liveSince?.at, now), gap: spanText(v.origin.gapSeconds ?? 0, w.span) }) };
    case "error_before_change":
      return { lead, warn: false, rest: w.main.errorBeforeChange };
    case "code_unchanged":
      return { lead, warn: false, rest: unchangedSeconds === null ? w.main.codeUnchangedPlain : fill(w.main.codeUnchanged, { span: spanText(unchangedSeconds, w.span) }) };
    default:
      return { lead, warn: false, rest: v.origin.reasons.map((r) => w.reasons[r]).join(w.main.reasonSep) };
  }
}

export interface MomentView {
  kind: string;
  time: string;
  label: string;
  /** 到下一个时刻隔了多久；不写为空串 */
  gap: string;
  tone: Tone;
}

/** 来龙去脉的几个时刻：新引入时「开始运行」标黄，出错的标红（调用方的问题不标红） */
export function momentsView(v: ErrorCodeView, w: Words["main"], span: SpanWords, now: Date, calm: boolean): MomentView[] {
  return v.timeline.map((m) => ({
    kind: m.kind,
    time: shortDateTime(m.at, now),
    label: (m.before ? w.momentsBefore : w.moments)[m.kind],
    gap: m.gapSeconds === null ? "" : spanText(m.gapSeconds, span),
    tone: m.kind === "live" ? (v.headline.kind === "introduced" ? "warn" : "") : m.kind === "changed" || calm ? "" : "crit",
  }));
}

/** 没定位到行：为什么没有、怎么才能有、候选 */
export function notLocatedView(v: ErrorCodeView, w: Words["miss"], reasons: Codes) {
  const { fix } = v.headline;
  const n = v.candidates.length;
  return {
    why: w.why[fix] || fill(w.reasons, { list: v.reasons.map((r) => reasons[r]).join(w.reasonSep) }),
    how: w.how[fix],
    toSources: fix === "register_source" || fix === "allow_repo",
    lead: n === 0 ? "" : fill(v.method === "search" ? w.bySearch : w.byMatch, { n }),
    candidates: v.candidates.map((c) => ({ at: atLine(c.repoPath, c.line), via: w.via[c.via] ?? "", url: c.url })),
  };
}

/** 路径:行；没有行号时只写路径 */
export const atLine = (path: string, line: number) => (line > 0 ? `${path}:${line}` : path);

/** 位置分成文件名（带行号）与目录 */
export function locationOf(path: string, line: number): { file: string; dir: string } {
  const cut = path.lastIndexOf("/") + 1;
  return { file: atLine(path.slice(cut), line), dir: path.slice(0, cut) };
}

const JVM_FILE = /\.(java|kt|scala|groovy)$/;

/** 函数名写短：Go 去掉导入路径，JVM 只留「类.方法」；其余照写（全名在悬停提示里） */
export function shortFunction(fn: string, file: string): string {
  const slash = fn.lastIndexOf("/");
  if (slash >= 0) return fn.slice(slash + 1);
  return JVM_FILE.test(file) ? fn.split(".").slice(-2).join(".") : fn;
}

/** 「从哪调过来的」：先列的几层（序号、与上一层隔着几层）、往里几层、再往外收起的一句 */
export function callPathView(p: CallPath, frames: readonly unknown[], truncated: boolean, w: Words["path"]) {
  const rest = p.restOwn + p.restLib;
  const parts = [p.restOwn > 0 && fill(w.restOwn, { n: p.restOwn }), p.restLib > 0 && fill(w.restLib, { n: p.restLib })].filter(Boolean).join(w.restSep);
  let restText = "";
  if (p.listed.length === 0) restText = fill(w.noOwn, { n: frames.length });
  else if (rest > 0) restText = fill(truncated ? w.restAtLeast : w.rest, { n: rest, parts });
  return {
    rows: p.listed.map((s, i) => ({ frame: s.frame, no: i + 1, gap: s.libBefore > 0 ? fill(w.gap, { n: s.libBefore }) : "" })),
    inner: p.inner > 0 ? fill(w.inner, { n: p.inner }) : "",
    rest: restText,
  };
}

/** 都出在哪（后端归纳成一种） */
export function atText(c: ErrorGroupDetail["concentration"], w: Words["now"]["at"]): string {
  if (c.kind === "one_pod") return c.node ? fill(w.one_pod_node, { node: c.node }) : w.one_pod;
  if (c.kind === "one_node") return fill(c.pods > 1 ? w.one_node : w.one_node_plain, { node: c.node });
  return fill(w[c.kind], { n: c.pods, pct: c.pct });
}

/** 一回从什么时候到什么时候 */
export function episodeRange(e: Episode, w: Words["now"], now: Date): string {
  return e.endedAt === "" ? fill(w.ongoing, { at: shortDateTime(e.startedAt, now) }) : rangeText(e.startedAt, e.endedAt);
}

/** 以前出现过几回。seenBefore（后端判）：早就见过、只是更早的没有单独记成一回，不说「第一次」「只有这一回」 */
export function recurrenceText(r: ErrorGroupDetail["recurrence"], firstSeen: string, w: Words["now"], now: Date): string {
  const first = shortDateTime(firstSeen, now);
  if (!r.current) return r.seenBefore ? fill(w.seenBefore, { first }) : w.notRecorded;
  if (r.earlier === 0 || !r.previous) {
    if (r.seenBefore) {
      return r.current.endedAt === ""
        ? fill(w.seenBeforeNow, { first, at: shortDateTime(r.current.startedAt, now) })
        : fill(w.seenBeforeOnce, { first, range: episodeRange(r.current, w, now), n: r.current.count });
    }
    if (r.current.endedAt !== "") return fill(w.onlyOnce, { range: episodeRange(r.current, w, now), n: r.current.count });
    return fill(w.firstTime, { at: shortDateTime(r.current.startedAt, now) });
  }
  const atLeast = r.earlierAtLeast || r.seenBefore;
  if (r.earlier === 1 && !atLeast) return fill(w.once, { range: episodeRange(r.previous, w, now), n: r.previous.count });
  return fill(atLeast ? w.manyAtLeast : w.many, { n: r.earlier, at: first });
}

/** 挂着的事件查到哪一步；只查清了直接原因的写明是哪一样、根本原因还不确定；没有读结论的权限时为空串 */
export function incidentNote(i: NonNullable<ErrorGroupDetail["incident"]>, w: Words["now"]): string {
  if (i.causeKind === "direct") return fill(i.hasFix ? w.partialFix : w.partial, { pct: i.causePct });
  return fill(i.investigation === "done" && i.hasFix ? w.doneFix : w.investigation[i.investigation], { pct: i.confidencePct });
}

/** 各维度各占多少：全在一个取值上的（后端单列）补成 100% 的一行，排在后面 */
export function shareRows(spread: ErrorDimension[], only: ErrorGroupDetail["dimensionsOnly"], total: number): ErrorDimension[] {
  return [...spread, ...only.map((o) => ({ ...o, count: total, pct: 100 }))];
}

/** 样例上面那一句：信息都一样时只说一次（代码下面已经写了就不重复）；不一样时每条各写各的 */
export function samplesLead(c: ErrorGroupDetail["sampleCommon"], n: number, shownAbove: boolean, w: Words["requests"]): { text: string; message: string; perRow: boolean } {
  if (!c.sameMessage) return { text: "", message: "", perRow: true };
  if (!c.message) return { text: "", message: "", perRow: false };
  if (n < 2) return { text: "", message: shownAbove ? "" : c.message, perRow: false };
  return shownAbove ? { text: fill(w.same, { n }), message: "", perRow: false } : { text: fill(w.sameWith, { n }), message: c.message, perRow: false };
}

/** Pod 名只写末尾一段（全名在悬停提示里）：带随机后缀的写「…mr8rp」，短的照写 */
export function podTail(pod: string): string {
  return pod.length <= 12 ? pod : `…${pod.slice(pod.lastIndexOf("-") + 1)}`;
}

/** 出错那一行的缩进：报错信息写在它下面，与它对齐 */
export const messageIndent = (line: string) => /^\s*/.exec(line)?.[0] ?? "";
