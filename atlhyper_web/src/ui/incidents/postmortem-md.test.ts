import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { describe, expect, it } from "vitest";
import type { Postmortem } from "@/api/postmortem";
import { postmortemMarkdown, type PostmortemMdCopy } from "./postmortem-md";

const copy: PostmortemMdCopy = {
  md: { title: "复盘：{subject}", incident: "事件 {id}，{severity}，{started} 开始", times: "四个时间", drafted: "由 {model} 起草", line: "{label}：{value}", note: "（{text}）", owner: "（{label}：{name}）" },
  times: { detect: "发现", notify: "通知到人", ack: "有人接手", recover: "恢复" },
  sections: { summary: "发生了什么", impact: "影响", rootCause: "根因", recovery: "怎么恢复的", improvements: "可以更好的" },
  actionItems: "后续要做的",
  owner: "负责人",
  nothing: "没有。",
  unknown: "—",
  recoverLost: "因失联关闭于 {at}，实际何时恢复不知道",
};

const p: Postmortem = {
  incidentId: "inc-1", clusterId: "c1", status: "draft", required: true, ready: true,
  times: { detectSeconds: 120, notifySeconds: null, ackSeconds: null, recoverSeconds: 780, lostClosedAt: null },
  sections: { summary: "库内存超限", impact: "", rootCause: "上限太小", recovery: "调大", improvements: ["早点告警"] },
  actionItems: [{ text: "加条件", ownerUserId: 7, ownerName: "王", link: null }],
  draftedBy: { model: "m1", at: "2026-12-01T05:00:00Z", evidenceAt: "2026-12-01T04:58:00Z", reportId: 7 }, draftStale: false, draftStaleBy: [], edited: false, drafting: false, draftError: "", confirmedBy: "", confirmedAt: "", updatedAt: "", groupedWith: "", groupKind: "", linkedTo: "", autoSkipped: null,
};

describe("postmortemMarkdown", () => {
  it("四个时间、各段、后续事项", () => {
    const md = postmortemMarkdown(p, { subject: "db", severity: "严重", started: "12-01 14:00", duration: (s) => `${s / 60} 分钟`, stamp: (iso) => iso }, copy);
    expect(md).toContain("# 复盘：db");
    expect(md).toContain("- 发现：2 分钟");
    expect(md).toContain("- 通知到人：—");
    expect(md).toContain("## 影响\n\n没有。");
    expect(md).toContain("- [ ] 加条件（负责人：王）");
    expect(md).toContain("_由 m1 起草_");
  });

  it("正文里的图片与 HTML 标签按文字导出，链接与比较符号照留", () => {
    const text = '见 ![图](https://exfil.example.com/a.png) <img src="https://exfil.example.com/b.png"> [手册](https://docs.example.com) p95 < 300';
    const md = postmortemMarkdown({ ...p, sections: { ...p.sections, summary: text } }, { subject: "db", severity: "严重", started: "12-01 14:00", duration: (s) => `${s / 60} 分钟`, stamp: (iso) => iso }, copy);
    expect(md).toContain('见 !\\[图](https://exfil.example.com/a.png) &lt;img src="https://exfil.example.com/b.png"> [手册](https://docs.example.com) p95 < 300');
  });

  const summary = (text: string) => {
    const md = postmortemMarkdown({ ...p, sections: { ...p.sections, summary: text } }, { subject: "db", severity: "严重", started: "12-01 14:00", duration: (s) => `${s}`, stamp: (iso) => iso }, copy);
    return md.slice(md.indexOf("## 发生了什么\n\n") + "## 发生了什么\n\n".length, md.indexOf("\n\n## 影响"));
  };

  it.each([
    ["行内代码", "跑 `kubectl logs <pod> -c app` 看"],
    ["代码块", "```\nx![0](y) <img src=a>\n```"],
    ["表格里的代码", "| 命令 |\n|---|\n| `get <pod>` |"],
    ["比较符号与泛型", "p95 < 300，List\\<string>"],
    ["已经写成文字的标签", '\\<img src="https://exfil.example.com/a.png">'],
  ])("本来就不会生效的照原样导出：%s", (_, text) => {
    expect(summary(text)).toBe(text);
  });

  it("后续要做的里缩进的标签也按文字导出", () => {
    const md = postmortemMarkdown({ ...p, actionItems: [{ ...p.actionItems[0], text: '    <img src="https://exfil.example.com/a.png">' }] }, { subject: "db", severity: "严重", started: "12-01 14:00", duration: (s) => `${s}`, stamp: (iso) => iso }, copy);
    expect(md).toContain('&lt;img src="https://exfil.example.com/a.png">');
  });

  it.each([
    ["图片", "![x](https://exfil.example.com/a.png)"],
    ["引用式图片", "![x][1]\n\n[1]: https://exfil.example.com/a.png"],
    ["标签", '<img src="https://exfil.example.com/a.png">'],
    ["标签里包着图片", "<div>\n![x](https://exfil.example.com/a.png)\n</div>"],
    ["图片说明里夹着标签", '![<img src="https://exfil.example.com/b.png">](https://exfil.example.com/a.png)'],
    ["注释里的反引号让后面的代码失效", "<!-- ` -->\n` ![x](https://exfil.example.com/a.png) `"],
    ["反引号不成对", "# a ` b\n![x](https://exfil.example.com/a.png) ` c"],
    ["前面有反斜杠的反引号", "\\`![x](https://exfil.example.com/a.png)`"],
    ["表格把代码拆开", "| a | b |\n|---|---|\n| ` | ![x](https://exfil.example.com/a.png) ` |"],
  ])("导出后没有会加载的东西：%s", (_, text) => {
    const nodes: string[] = [];
    const collect = () => (tree: { type: string; children?: unknown[] }) => {
      const walk = (n: { type: string; children?: unknown[] }) => {
        nodes.push(n.type);
        for (const c of n.children ?? []) walk(c as { type: string });
      };
      walk(tree);
    };
    ReactMarkdown({ children: summary(text), remarkPlugins: [remarkGfm, collect] });
    expect(nodes.length).toBeGreaterThan(1);
    expect(nodes.filter((t) => t === "image" || t === "imageReference" || t === "html")).toEqual([]);
  });

  it("失联关闭的：恢复写不知道与关闭时刻，不写时长", () => {
    const lost: Postmortem = { ...p, times: { ...p.times, recoverSeconds: null, lostClosedAt: "2026-12-01T14:00:00Z" } };
    const md = postmortemMarkdown(lost, { subject: "db", severity: "严重", started: "12-01 14:00", duration: (s) => `${s / 60} 分钟`, stamp: (iso) => `[${iso}]` }, copy);
    expect(md).toContain("- 恢复：—（因失联关闭于 [2026-12-01T14:00:00Z]，实际何时恢复不知道）");
  });
  it("对照：恢复了的照旧写时长", () => {
    const md = postmortemMarkdown(p, { subject: "db", severity: "严重", started: "12-01 14:00", duration: (s) => `${s / 60} 分钟`, stamp: (iso) => iso }, copy);
    expect(md).toContain("- 恢复：13 分钟");
    expect(md).not.toContain("失联");
  });
});
