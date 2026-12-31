/**
 * 文案里的「Agent」说的是谁：每台节点上只采本机数据的那个才叫 Agent；集群里上报、读 K8s、执行操作的叫 Station。
 * v3 里集群的那一个叫 Agent，v4 改了：写「Agent 离线」「等 Agent 超时」就是说错了。
 * 说旧版的写「Station 或 v3 的 Agent」：连着这一版主控的可能是任意一种。
 */
import { describe, expect, it } from "vitest";
import { podReasonsEn, podReasonsJa, podReasonsZh } from "./locales/pod-reasons";
import { copyLeaves } from "./locales/copy-leaves";
import { en } from "./locales/en";
import { ja } from "./locales/ja";
import { zh } from "./locales/zh";

/** 说的不是我们的 Agent：别人的产品名、OpenTelemetry 约定里的名字、变量名（AGENT_*）、占位的参数名 */
const SOMEONE_ELSES = /OpenTelemetry Java Agent|agent\.diskHealth\.enabled|invoke_agent|gen_ai\.agent\.name|AGENT_[A-Z_]+|\{\w+\}/g;
const V3 = { zh: /Station 或 v3 的 Agent/g, en: /Station or v3 Agent/g, ja: /Station または v3 の Agent/g };
const AGENT = /agent|エージェント|智能体|代理程序/i;

/**
 * 说的是每台节点上那个 Agent 的，登记在这里：哪一条、说的是谁。三种语言同一条。
 * 新写一条带「Agent」的文案时先想清楚说的是谁：上报、执行指令、读 K8s 的是 Station
 */
const PER_NODE: Record<string, string> = {
  "ui.insight.codes.infra.agents_unheard": "各台节点上的那个：连不到 Station",
  "ui.infra.nodes.emptyUnheard": "同上",
  "ui.notify.cond.builtin.how.node_agent_gone": "同上：一台节点上的断了",
  "ui.environment.names.station": "同上：和 Station 并列的那个",
  "ui.environment.words.environment.nodes.partly": "同上：没有送来的那几台上的",
  "ui.environment.words.environment.nodes.none": "同上",
  "ui.environment.words.environment.apps_stranded.why": "同上：收这台节点上的应用发来的",
  "ui.environment.words.environment.windows.why": "同上：只装在 Linux 上",
  "ui.environment.words.environment.virtual.why": "同上",
  "ui.whoUses.states.agent_old": "装在外面的机器上的那个",
  "ui.whoUses.states.agent_old_node": "每台节点上的那个，跟着安装包升级",
  "ui.machines.install.what": "装在外面的机器上的那个：和节点上的一样，只采本机的",
  "ui.machines.install.run": "同上",
  "ui.machines.revoke.body": "同上",
  "ui.machines.collect.mac.denied": "同上：路径里的程序名",
  "ui.machines.program.title": "同上：它是哪一版、从网页更新",
  "ui.machines.program.one.title": "同上",
  "ui.machines.program.all.title": "同上",
  "ui.machines.program.carried": "同上",
  "ui.machines.program.carriedAt": "同上",
  "ui.machines.program.carriedNone": "同上",
  "ui.audit.resources.machine_program": "同上",
};

const LOCALES = {
  zh: copyLeaves({ ...zh, podReasons: podReasonsZh }),
  en: copyLeaves({ ...en, podReasons: podReasonsEn }),
  ja: copyLeaves({ ...ja, podReasons: podReasonsJa }),
};

describe("文案里的 Agent", () => {
  for (const [lang, leaves] of Object.entries(LOCALES) as [keyof typeof LOCALES, Map<string, string>][]) {
    it(`${lang}：说到 Agent 的都登记了说的是谁`, () => {
      const says = (text: string) => AGENT.test(text.replace(SOMEONE_ELSES, "").replace(V3[lang], ""));
      expect([...leaves].filter(([key, text]) => says(text) && !PER_NODE[key]).map(([key, text]) => `${key}: ${text}`)).toEqual([]);
      expect(Object.keys(PER_NODE).filter((key) => !says(leaves.get(key) ?? "")), "登记了、文案里已经没有的").toEqual([]);
    });
  }

  it("说旧版的那些，三种语言是同一批、同一种写法", () => {
    const old = (lang: keyof typeof LOCALES) => [...LOCALES[lang]].filter(([, text]) => text.search(V3[lang]) >= 0).map(([key]) => key).sort();
    expect(old("zh").length).toBeGreaterThan(0);
    expect(old("en")).toEqual(old("zh"));
    expect(old("ja")).toEqual(old("zh"));
  });
});
