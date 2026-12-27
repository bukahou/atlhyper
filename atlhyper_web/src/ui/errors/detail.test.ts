import { describe, expect, it } from "vitest";
import type { ErrorCodeView } from "@/api/code";
import type { ErrorGroupDetail } from "@/api/errors";
import { uiJa } from "@/i18n/locales/ui-ja";
import { uiZh } from "@/i18n/locales/ui-zh";
import {
  atText, callPathView, episodeRange, headlineView, incidentNote, locationOf, messageIndent, momentsView, notLocatedView, podTail, recurrenceText, samplesLead, shareRows, shortFunction,
} from "./detail";

const x = uiZh.errors.detail;
const span = uiZh.time.span;
const now = new Date("2026-12-22T03:00:00Z");
type Origin = ErrorCodeView["origin"];

const origin = (o: Partial<Origin>): Origin => ({ verdict: "unknown", reasons: [], lines: [], lastChange: null, liveSince: null, firstSeen: null, releasesBefore: [], gapSeconds: null, ...o });
const view = (v: Partial<ErrorCodeView>): ErrorCodeView =>
  ({
    source: { repo: "example-org/example-repo", revision: "", short: "abc1234", repoBasis: "image", revisionBasis: "image", sampleRevision: "pod", private: false },
    method: "stack", precision: "line", reasons: [], frames: [], candidates: [], treeTruncated: false, samplePod: "", sampleAt: "", timeline: [], releasesBeforeEpisode: [],
    callPath: { inner: 0, listed: [], restOwn: 0, restLib: 0 }, headline: { kind: "undecided", unchangedSeconds: null, fix: "" }, primary: null, origin: origin({}), ...v,
  }) as ErrorCodeView;

describe("主卡的结论一句", () => {
  const words = { main: x.main, reasons: uiZh.codeLocate.origin.reasons, span };
  it("新引入：随哪次发布、上线多久后开始出错，标黄", () => {
    const v = view({ headline: { kind: "introduced", unchangedSeconds: null, fix: "" }, origin: origin({ verdict: "introduced", gapSeconds: 120, liveSince: { at: "2026-12-20T10:23:00Z", revision: "240520a", basis: "history", historyFrom: "" } }) });
    const h = headlineView(v, words, now);
    expect(h.lead).toBe("新引入");
    expect(h.rest).toMatch(/^12-20 \d\d:23 的发布带进来的，上线 2 分钟后开始出错$/);
    expect(h.warn).toBe(true);
  });
  it("上线很久才第一次出错：不写成刚引入的，不标黄，「开始运行」也不标", () => {
    const v = view({
      headline: { kind: "introduced_late", unchangedSeconds: null, fix: "" },
      origin: origin({ verdict: "introduced", gapSeconds: 46 * 86400, liveSince: { at: "2026-11-04T10:23:00Z", revision: "240520a", basis: "history", historyFrom: "" } }),
      timeline: [{ kind: "live", at: "2026-11-04T10:23:00Z", before: false, gapSeconds: 46 * 86400 }],
    });
    const h = headlineView(v, words, now);
    expect(h).toMatchObject({ lead: "早先引入", warn: false });
    expect(h.rest).toMatch(/^11-04 \d\d:23 的发布带进来的，上线 46 天后才第一次出错$/);
    expect(momentsView(v, x.main, span, now, false)[0].tone).toBe("");
    expect(headlineView(v, { ...words, main: uiJa.errors.detail.main }, now).lead).toBe("以前のリリースで混入");
  });
  it("旧问题：这几行多久没改过；不知道多久时不写", () => {
    const v = view({ headline: { kind: "code_unchanged", unchangedSeconds: 80 * 86400, fix: "" } });
    expect(headlineView(v, words, now)).toEqual({ lead: "旧问题", rest: "这几行 80 天没改过，有发布记录以来就是这样", warn: false });
    expect(headlineView(view({ headline: { kind: "code_unchanged", unchangedSeconds: null, fix: "" } }), words, now).rest).toBe("有发布记录以来，这几行就没改过");
    expect(headlineView(view({ headline: { kind: "error_before_change", unchangedSeconds: 3600, fix: "" } }), words, now).rest).toBe("改这几行的提交上线之前，就有这种错误了");
  });
  it("说不清时写原因", () => {
    const v = view({ origin: origin({ reasons: ["no_history", "github_failed"] }) });
    expect(headlineView(v, words, now)).toEqual({ lead: "说不清是新是旧", rest: "没有这个工作负载的版本历史；调 GitHub 没成功", warn: false });
  });
});

describe("来龙去脉的几个时刻", () => {
  it("新引入时「开始运行」标黄、出错的两个标红，隔了多久写在它后面；真正更早的换一种说法", () => {
    const v = view({
      headline: { kind: "introduced", unchangedSeconds: null, fix: "" },
      timeline: [
        { kind: "changed", at: "2026-12-20T10:15:00Z", before: false, gapSeconds: null },
        { kind: "live", at: "2026-12-20T10:23:00Z", before: false, gapSeconds: 120 },
        { kind: "first_seen", at: "2026-12-20T10:25:00Z", before: false, gapSeconds: null },
        { kind: "episode", at: "2026-12-22T02:44:00Z", before: false, gapSeconds: null },
      ],
    });
    const ms = momentsView(v, x.main, span, now, false);
    expect(momentsView(v, x.main, span, now, true).map((m) => m.tone)).toEqual(["", "warn", "", ""]);
    expect(ms.map((m) => m.tone)).toEqual(["", "warn", "crit", "crit"]);
    expect(ms.map((m) => m.gap)).toEqual(["", "2 分钟", "", ""]);
    expect(ms[1].label).toBe("随发布开始运行");
    const old = momentsView(view({ headline: { kind: "code_unchanged", unchangedSeconds: 1, fix: "" }, timeline: [{ kind: "live", at: "2026-12-01T00:00:00Z", before: true, gapSeconds: null }] }), x.main, span, now, false);
    expect(old[0]).toMatchObject({ label: "那时已经在运行", tone: "" });
  });
});

describe("没定位到行", () => {
  it("说为什么没有、怎么才能有、候选", () => {
    const v = view({ method: "search", headline: { kind: "not_located", unchangedSeconds: null, fix: "record_exception" }, candidates: [{ repoPath: "src/routes/cart.ts", line: 0, via: "search", url: "u" }, { repoPath: "src/a.ts", line: 9, via: "stack", url: "u" }] });
    const m = notLocatedView(v, x.miss, uiZh.codeLocate.reasons);
    expect(m.why).toBe("这种错误没带调用栈，日志里也没有源码位置。");
    expect(m.how).toContain("exception.stacktrace");
    expect(m.lead).toBe("按路由在仓库里搜到 2 处，可能相关：");
    expect(m.candidates).toEqual([{ at: "src/routes/cart.ts", via: "写着这个路由", url: "u" }, { at: "src/a.ts:9", via: "调用栈里的文件名对得上", url: "u" }]);
    expect(m.toSources).toBe(false);
  });
  it("没有能做的时按原因说；要登记仓库时给去处", () => {
    const none = notLocatedView(view({ reasons: ["no_own_frame"], headline: { kind: "not_located", unchangedSeconds: null, fix: "" } }), x.miss, uiZh.codeLocate.reasons);
    expect(none).toMatchObject({ why: "调用栈里没有一帧在这个服务的仓库里。", how: "", lead: "", candidates: [] });
    expect(notLocatedView(view({ headline: { kind: "not_located", unchangedSeconds: null, fix: "register_source" } }), x.miss, uiZh.codeLocate.reasons).toSources).toBe(true);
  });
});

describe("从哪调过来的", () => {
  const frame = (fn: string, cls: "own" | "lib") => ({ function: fn, file: `${fn}.go`, line: 1, class: cls });
  const frames = [frame("shop/items.at", "own"), frame("net/http.f", "lib"), frame("shop/route", "own"), frame("net/http.g", "lib")];
  it("先列的几层带序号与隔着几层；收起的一句写两种各几层，0 的不写", () => {
    const p = callPathView({ inner: 0, listed: [{ frame: 0, libBefore: 0 }, { frame: 2, libBefore: 1 }], restOwn: 0, restLib: 1 }, frames, false, x.path);
    expect(p.rows).toEqual([{ frame: 0, no: 1, gap: "" }, { frame: 2, no: 2, gap: "隔着 1 层框架和标准库" }]);
    expect(p.rest).toBe("再往外 1 层：框架和标准库 1 层");
    expect(p.inner).toBe("");
    expect(callPathView({ inner: 2, listed: [{ frame: 2, libBefore: 0 }], restOwn: 5, restLib: 14 }, frames, true, x.path)).toMatchObject({ inner: "往里还有 2 层框架和标准库，错误是在那里抛出的", rest: "再往外至少 19 层：自己的代码 5 层，框架和标准库 14 层" });
  });
  it("外面没有别的层时不写；全是框架时说没有自己的代码", () => {
    expect(callPathView({ inner: 0, listed: [{ frame: 0, libBefore: 0 }], restOwn: 0, restLib: 0 }, frames.slice(0, 1), false, x.path).rest).toBe("");
    expect(callPathView({ inner: 0, listed: [], restOwn: 0, restLib: 4 }, frames, false, x.path)).toMatchObject({ rows: [], rest: "没有这个服务自己的代码：4 层都是框架和标准库" });
  });
  it("函数名：Go 去掉导入路径，JVM 只留类与方法；其余照写", () => {
    expect(shortFunction("example.com/shop/internal/items.(*Store).At", "x.go")).toBe("items.(*Store).At");
    expect(shortFunction("com.example.shop.CheckoutController.post", "CheckoutController.java")).toBe("CheckoutController.post");
    expect(shortFunction("app.views.checkout", "/app/views.py")).toBe("app.views.checkout");
  });
  it("位置：文件名与目录分开", () => {
    expect(locationOf("internal/items/items.go", 43)).toEqual({ file: "items.go:43", dir: "internal/items/" });
    expect(locationOf("main.go", 0)).toEqual({ file: "main.go", dir: "" });
  });
});

describe("侧卡", () => {
  it("都出在：每一种都有说法", () => {
    const at = (c: Partial<ErrorGroupDetail["concentration"]>) => atText({ kind: "none", pod: "", node: "", pods: 0, pct: 0, ...c }, x.now.at);
    expect(at({ kind: "one_pod", pod: "web-1", node: "node-a", pods: 1 })).toBe("node-a 上的一个 Pod");
    expect(at({ kind: "one_pod", pod: "web-1", pods: 1 })).toBe("一个 Pod");
    expect(at({ kind: "one_node", node: "node-a", pods: 3 })).toBe("node-a 上的几个 Pod");
    expect(at({ kind: "one_node", node: "node-a", pods: 0 })).toBe("node-a 上");
    expect(at({ kind: "mostly_pod", pod: "web-1", pods: 3, pct: 85 })).toBe("多数在一个 Pod 上（85%）");
    expect(at({ kind: "even_pods", pods: 3 })).toBe("3 个 Pod 都有，比例相近");
    expect(at({ kind: "none" })).toBe("没有共同点");
    for (const kind of ["empty", "several_pods", "unknown"] as const) expect(at({ kind, pods: 2 })).not.toBe("");
  });
  it("以前：第一次、一回、好几回、至少几回、还没记下", () => {
    const ep = (startedAt: string, endedAt: string, count: number) => ({ startedAt, endedAt, count, incidentId: "" });
    const cur = ep("2026-12-22T02:44:00Z", "", 418);
    const prev = ep("2026-12-20T10:25:00Z", "2026-12-20T11:52:00Z", 930);
    const text = (r: ErrorGroupDetail["recurrence"]) => recurrenceText(r, "2026-11-18T00:00:00Z", x.now, now);
    expect(text({ current: null, previous: null, earlier: 0, earlierAtLeast: false, seenBefore: false })).toBe("刚出现，还没记下来（一两分钟后再看）");
    expect(text({ current: cur, previous: null, earlier: 0, earlierAtLeast: false, seenBefore: false })).toMatch(/^这是第一次出现：12-22 \d\d:44 起$/);
    expect(text({ current: prev, previous: null, earlier: 0, earlierAtLeast: false, seenBefore: false })).toBe(`只出现过这一回：${episodeRange(prev, x.now, now)}，930 次`);
    expect(text({ current: cur, previous: prev, earlier: 1, earlierAtLeast: false, seenBefore: false })).toBe(`出现过 1 回：${episodeRange(prev, x.now, now)}，930 次`);
    expect(text({ current: cur, previous: prev, earlier: 6, earlierAtLeast: false, seenBefore: false })).toMatch(/^出现过 6 回，第一次在 11-18/);
    expect(text({ current: cur, previous: prev, earlier: 9, earlierAtLeast: true, seenBefore: false })).toMatch(/^出现过至少 9 回/);
    // 早就见过、只是更早的没有单独记成一回：不说第一次、不说只有这几回
    const seen = { seenBefore: true, earlierAtLeast: false };
    expect(text({ ...seen, current: cur, previous: null, earlier: 0 })).toMatch(/^11-18 \d\d:00 起就有，不是第一次；这一回从 12-22 \d\d:44 开始$/);
    expect(text({ ...seen, current: prev, previous: null, earlier: 0 })).toMatch(/^11-18 \d\d:00 起就有，不是第一次；最近记下的一回：12-20 .*，930 次$/);
    expect(text({ ...seen, current: cur, previous: prev, earlier: 1 })).toMatch(/^出现过至少 1 回，第一次在 11-18/);
    expect(text({ ...seen, current: null, previous: null, earlier: 0 })).toMatch(/^11-18 \d\d:00 起就有，不是第一次/);
    expect(episodeRange(cur, x.now, now)).toMatch(/起，还在出现$/);
  });
  it("没有权限时：事件只说有这一起、不写查到哪一步，样例那一句空着", () => {
    const inc = (i: Partial<NonNullable<ErrorGroupDetail["incident"]>>) => incidentNote({ id: "inc-1", subjectType: "service", subjectName: "checkout", state: "incident", investigation: "none", confidencePct: 0, hasFix: false, causeKind: "", causePct: 0, ...i }, x.now);
    expect(inc({ investigation: "hidden" })).toBe("");
    expect(samplesLead({ sameMessage: false, message: "", sameRequest: false, rootService: "", rootOperation: "" }, 0, false, x.requests).text).toBe("");
    expect(inc({ investigation: "running" })).toBe("AtlHyper 正在查");
    expect(inc({ investigation: "done", confidencePct: 90, hasFix: true })).toBe("AtlHyper 查过：把握 90%，有改法");
    expect(inc({ investigation: "done", confidencePct: 40 })).toBe("AtlHyper 查过：把握 40%");
    expect(inc({ investigation: "done", confidencePct: 80, causeKind: "root", causePct: 80 })).toBe("AtlHyper 查过：把握 80%");
    expect(inc({ investigation: "done", confidencePct: 40, causeKind: "direct", causePct: 90 })).toBe("AtlHyper 查清了直接原因（把握 90%），根本原因还不确定");
    expect(inc({ investigation: "done", confidencePct: 40, causeKind: "direct", causePct: 90, hasFix: true })).toBe("AtlHyper 查清了直接原因（把握 90%），根本原因还不确定；有改法");
  });
  it("各占多少：只有一个取值的算 100%，每个维度排在一起", () => {
    expect(shareRows([{ field: "pod", value: "a", count: 2, pct: 50 }], [{ field: "node", value: "n", }], 4)).toEqual([{ field: "pod", value: "a", count: 2, pct: 50 }, { field: "node", value: "n", count: 4, pct: 100 }]);
  });
});

describe("出错的请求", () => {
  const common = { sameMessage: true, message: "boom", sameRequest: true, rootService: "", rootOperation: "" };
  it("报错都一样：代码下面已经写了就不再重复那一句；只有一条时直接写", () => {
    expect(samplesLead(common, 5, true, x.requests)).toEqual({ text: "5 条的错误信息都一样，只列不同的地方", message: "", perRow: false });
    expect(samplesLead(common, 5, false, x.requests)).toEqual({ text: "5 条的错误信息都一样：", message: "boom", perRow: false });
    expect(samplesLead(common, 1, true, x.requests)).toEqual({ text: "", message: "", perRow: false });
    expect(samplesLead(common, 1, false, x.requests)).toEqual({ text: "", message: "boom", perRow: false });
    expect(samplesLead({ ...common, sameMessage: false, message: "" }, 5, false, x.requests)).toEqual({ text: "", message: "", perRow: true });
    expect(samplesLead({ ...common, message: "" }, 5, false, x.requests)).toEqual({ text: "", message: "", perRow: false });
  });
  it("Pod 只写末尾一段；报错信息与出错那一行对齐", () => {
    expect(podTail("checkout-6f46987b45-mr8rp")).toBe("…mr8rp");
    expect(podTail("web-0")).toBe("web-0");
    expect(messageIndent("\t\treturn items[n]")).toBe("\t\t");
    expect(messageIndent("x")).toBe("");
  });
});
