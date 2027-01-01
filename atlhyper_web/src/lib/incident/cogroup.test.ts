import { describe, expect, it } from "vitest";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { incidentsEn } from "@/i18n/locales/ui-incidents-en";
import { whatEn } from "@/i18n/locales/ui-what-en";
import { whatJa } from "@/i18n/locales/ui-what-ja";
import { whatZh } from "@/i18n/locales/ui-what-zh";
import { enIncidentDetail } from "@/i18n/locales/incident-en";
import { jaIncidentDetail } from "@/i18n/locales/incident-ja";
import { zhIncidentDetail } from "@/i18n/locales/incident-zh";
import { coGroupLines, coGroupPostmortemText, coGroupTitle, groupedSkipText, sharedText, staleConclusionText } from "./cogroup";
import type { IncidentCoGroup } from "@/types/incident-grouping";

const span = { minutes: "{n} 分钟", hours: "{n} 小时", days: "{n} 天" };
const member = (id: string, name: string) => ({ incidentId: id, subject: `_cluster/host/${name}`, subjectType: "host", subjectName: name, state: "incident", severity: "high" });
const group = (representative: boolean) => ({
  id: "inc-a", representative, size: 16, windowSeconds: 120,
  members: [member("inc-a", "a.example.com"), member("inc-b", "b.example.com")],
}) as IncidentCoGroup;

describe("coGroupLines", () => {
  it("代表：这一组的调查在这里；组员：与另外 N−1 起同时发生、调查见代表（带代表的名字与编号）", () => {
    const rep = coGroupLines(group(true), incidentsZh.coGroup, span);
    expect(rep.head).toBe("这一组的调查在这里：同一时刻同一条检测在 16 起事件的对象上一起触发，只自动调查、自动起草复盘这一起");
    expect(rep.aside).toBe("同一个集群、同一条检测、2 分钟之内开立的归成一组：只是同时发生，不一定是谁引起了谁");
    expect(rep.representative).toBeNull();
    const m = coGroupLines(group(false), incidentsZh.coGroup, span);
    expect(m.head).toBe("这一起与另外 15 起同时发生，调查与复盘见代表那一起：");
    expect(m.representative).toEqual({ id: "inc-a", name: "a.example.com" });
    expect(coGroupLines(group(false), incidentsJa.coGroup, span).head).toContain("15 件");
  });
});

describe("groupedSkipText", () => {
  it("时间线里 grouped 那一条：另外几起、调查在代表那一起", () => {
    expect(groupedSkipText({ groupSize: 16, groupIncidentId: "inc-a" }, zhIncidentDetail)).toBe("这一起与另外 15 起同一时刻由同一条检测触发，归成一组，只自动调查代表那一起");
    expect(groupedSkipText({ groupIncidentId: "inc-a" }, zhIncidentDetail)).toBe("这一起与同一时刻由同一条检测触发的几起归成一组，只自动调查代表那一起");
  });
});

// 同一组副本先后出同样的事（风险状态机开的）：页面、列表、时间线按这一种写，不写成「同一时刻同一条检测」
describe("副本组", () => {
  const replicas = (representative: boolean) => ({
    id: "inc-1", representative, kind: "replicas", size: 3, windowSeconds: 1800,
    members: [member("inc-1", "cache-0"), member("inc-2", "cache-1"), member("inc-3", "cache-2")],
  }) as IncidentCoGroup;
  it("代表、组员、右上角、列表折叠（中日文）", () => {
    const rep = coGroupLines(replicas(true), incidentsZh.coGroup, span);
    expect(rep.head).toBe("这一组的调查在这里：同一组副本先后有 3 起出了同样的问题，只自动调查、自动起草复盘这一起");
    expect(rep.aside).toBe("同一个工作负载、同一种问题、同一个容器名，30 分钟之内先后开立的归成一组");
    expect(rep.head).not.toContain("同一时刻");
    const m = coGroupLines(replicas(false), incidentsZh.coGroup, span);
    expect(m.head).toBe("这一起与同一组副本的另外 2 起先后出了同样的问题，调查与复盘见代表那一起：");
    expect(coGroupLines(replicas(true), incidentsJa.coGroup, span).head).toContain("3 件");
    expect(coGroupTitle(replicas(true), incidentsZh.coGroup)).toBe("同一组副本先后出同样的事");
    expect(coGroupTitle(group(true), incidentsZh.coGroup)).toBe("同一时刻一起出问题");
  });
  it("时间线 grouped：按组的种类写", () => {
    expect(groupedSkipText({ groupSize: 3, groupIncidentId: "inc-1", groupKind: "replicas" }, zhIncidentDetail)).toBe("这一起与同一组副本的另外 2 起先后出了同样的问题，归成一组，只自动调查代表那一起");
  });
});

// 代表的结论之后又有组员加入：结论上方一句「可能过时」（数由后端给）；没有为空
describe("staleConclusionText", () => {
  it("之后又有 N 起加入（中日文）；0 时为空", () => {
    expect(staleConclusionText(2, incidentsZh.investigation.groupJoined)).toBe("这份结论之后又有 2 起同类事件加入这一组，这份结论可能过时；可以在下面重新调查");
    expect(staleConclusionText(2, incidentsJa.investigation.groupJoined)).toContain("2 件");
    expect(staleConclusionText(0, incidentsZh.investigation.groupJoined)).toBe("");
  });
});

describe("节点组（一台节点出事时一起出的）", () => {
  const nodeGroup = (representative: boolean) => ({
    id: "inc-node", representative, kind: "node", size: 39, windowSeconds: 900,
    members: [{ incidentId: "inc-node", subject: "_cluster/node/node-a", subjectType: "node", subjectName: "node-a", state: "warning", severity: "high" }, member("inc-b", "b")],
  }) as IncidentCoGroup;
  it("代表是节点那一起；组员写调查见节点那一起；右上角写节点开立前后多久；列表折叠与时间线；日文同义", () => {
    expect(coGroupTitle(nodeGroup(true), incidentsZh.coGroup)).toBe("一台节点出事时一起出的");
    const rep = coGroupLines(nodeGroup(true), incidentsZh.coGroup, span);
    expect(rep.head).toBe("这一组的调查在这里：这台节点出了事，一起出的另外 38 起归到这一起，只自动调查、自动起草复盘这一起");
    expect(rep.aside).toBe("对象在这台节点上、在节点这一起开立前后 15 分钟之内开立的归成一组（Pod 在这台节点上，或 Service 的端点里有这台节点上的 Pod）；节点之间不通时，同时从外面打不开的入口、一起出事的别的节点也归进来");
    const m = coGroupLines(nodeGroup(false), incidentsZh.coGroup, span);
    expect(m.head).toBe("这一起与一台出事的节点归成一组（另外 38 起），调查与复盘见节点那一起：");
    expect(m.representative).toEqual({ id: "inc-node", name: "node-a" });
    expect(groupedSkipText({ groupSize: 39, groupIncidentId: "inc-node", groupKind: "node" }, zhIncidentDetail)).toBe("这一起与一台出事的节点归成一组（另外 38 起），只自动调查节点那一起");
    expect(groupedSkipText({ groupKind: "node" }, zhIncidentDetail)).toBe("这一起与一台出事的节点归成一组，只自动调查节点那一起");
    expect(coGroupTitle(nodeGroup(true), incidentsJa.coGroup)).toBe("1 台のノードの異常で同時に起きた問題");
    expect(coGroupLines(nodeGroup(false), incidentsJa.coGroup, span).head).toContain("38 件");
  });
});

describe("同一次发布带出的几起", () => {
  const release = (representative: boolean) => ({
    id: "inc-a", representative, size: 7, windowSeconds: 300, kind: "release",
    release: { origin: "argocd", app: "shop", revision: "abc1234" },
    members: [member("inc-a", "checkout"), member("inc-b", "gateway")],
  }) as IncidentCoGroup;
  it("标题、代表与组员那一句写明是哪一次发布（应用与提交号由后端给）", () => {
    expect(coGroupTitle(release(true), incidentsZh.coGroup)).toBe("同一次发布带出的几起");
    expect(coGroupLines(release(true), incidentsZh.coGroup, span).head).toBe("这一组的调查在这里：同一次发布（shop，提交 abc1234）之后 7 个服务先后出了问题，只自动调查、自动起草复盘这一起");
    expect(coGroupLines(release(false), incidentsZh.coGroup, span).head).toBe("这一起与另外 6 起是同一次发布（shop，提交 abc1234）带出的，调查与复盘见代表那一起：");
    expect(coGroupLines(release(true), incidentsZh.coGroup, span).aside).toContain("5 分钟之内");
    expect(coGroupLines(release(false), incidentsJa.coGroup, span).head).toContain("コミット abc1234");
  });
  it("时间线里 grouped 那一条按种类写成同一次发布", () => {
    expect(groupedSkipText({ groupSize: 7, groupIncidentId: "inc-a", groupKind: "release" }, zhIncidentDetail)).toBe("这一起与另外 6 起是同一次发布带出的，归成一组，只自动调查代表那一起");
    expect(groupedSkipText({ groupIncidentId: "inc-a", groupKind: "release" }, zhIncidentDetail)).toBe("这一起与同一次发布带出的几起归成一组，只自动调查代表那一起");
  });
});

describe("coGroupPostmortemText", () => {
  it("复盘页那一句按组的种类写：同一次发布写「同一次发布」，节点写节点那一起；没给种类按同一时刻", () => {
    expect(coGroupPostmortemText("release", incidentsZh.coGroup)).toContain("同一次发布");
    expect(coGroupPostmortemText("release", incidentsZh.coGroup)).not.toContain("同一时刻");
    expect(coGroupPostmortemText("node", incidentsZh.coGroup)).toContain("节点那一起");
    expect(coGroupPostmortemText("replicas", incidentsZh.coGroup)).toContain("同一组副本");
    expect(coGroupPostmortemText("simultaneous", incidentsZh.coGroup)).toBe(incidentsZh.coGroup.postmortem);
    expect(coGroupPostmortemText("", incidentsZh.coGroup)).toBe(incidentsZh.coGroup.postmortem);
    expect(coGroupPostmortemText("release", incidentsJa.coGroup)).toContain("同じリリース");
  });
});

// 一个原因弄坏一片的几种：说得出共同的那一处就写出来，说不出不编
describe("一个原因弄坏一片", () => {
  const shared = (kind: string, name: string, namespace = "", source = false, address = "") => ({ kind, namespace, name, address, source });
  const one = (kind: IncidentCoGroup["kind"], representative: boolean, s: IncidentCoGroup["shared"]) => ({ ...group(representative), kind, shared: s, size: 21 }) as IncidentCoGroup;

  it("同一分钟一起坏的：看得出共同点与看不出各一句", () => {
    expect(coGroupTitle(one("together", true, null), incidentsZh.coGroup)).toBe("同一分钟一起坏的");
    expect(coGroupLines(one("together", true, null), incidentsZh.coGroup, span, whatZh.shared).head).toContain("21 起本来互不相干，却在同一分钟一起坏了，多半是同一个原因，源头还不知道；");
    expect(coGroupLines(one("together", true, shared("database", "mysql:orders")), incidentsZh.coGroup, span, whatZh.shared).head).toContain("看得出它们都调用数据库 mysql:orders；");
  });
  it("各处的毛病不一样：不说多半是同一个原因", () => {
    for (const [incidents, words, likely] of [[incidentsZh, "可能是同一个原因，也可能是碰巧", "多半"], [incidentsJa, "偶然重なった可能性", "可能性が高い"], [incidentsEn, "could be one cause or coincidence", "probably"]] as const) {
      for (const s of [null, shared("node", "node-1")]) {
        const { head } = coGroupLines({ ...one("together", true, s), alike: false }, incidents.coGroup, span, whatZh.shared);
        expect(head).toContain(words);
        expect(head).not.toContain(likely);
      }
    }
  });
  it("共同的入口写出是哪个组件，共同的数据库写出是哪一个", () => {
    expect(coGroupLines(one("entry", false, shared("deployment", "tunnel", "edge", true)), incidentsZh.coGroup, span, whatZh.shared).head).toBe("从外面进来都要经过的 edge/tunnel 坏了，这一起是它带的（一共 21 起），调查与复盘见那个组件的一起：");
    expect(coGroupLines(one("dependency", false, shared("database", "mysql:orders", "", true)), incidentsZh.coGroup, span, whatZh.shared).head).toContain("它们都调用数据库 mysql:orders，");
  });
  it("同名的不止一处、没有库名的写出地址；没有权限看主机名的不编名字", () => {
    expect(sharedText(shared("database", "redis", "", false, "cache.shop"), whatZh.shared)).toBe("都调用数据库 redis@cache.shop");
    expect(sharedText(shared("database", "redis"), whatZh.shared)).toBe("都调用数据库 redis");
    expect(sharedText(shared("external", ""), whatZh.shared)).toBe("都调用集群外面的同一个地址");
    for (const what of [whatJa, whatEn]) expect(sharedText(shared("external", ""), what.shared)).toBe(what.shared.externalHidden);
  });
  it("时间线与复盘那一句三种语言、每一种都有", () => {
    for (const [detail, incidents] of [[zhIncidentDetail, incidentsZh], [jaIncidentDetail, incidentsJa], [enIncidentDetail, incidentsEn]] as const) {
      for (const kind of ["together", "entry", "dependency"] as const) {
        const texts = [groupedSkipText({ groupSize: 4, groupKind: kind }, detail), groupedSkipText({ groupKind: kind }, detail), coGroupPostmortemText(kind, incidents.coGroup), coGroupTitle(one(kind, true, null), incidents.coGroup)];
        for (const text of texts) expect(text).toBeTruthy();
        expect(texts[0]).toContain("3");
        expect(coGroupPostmortemText(kind, incidents.coGroup)).not.toBe(incidents.coGroup.postmortem);
      }
    }
  });
});
