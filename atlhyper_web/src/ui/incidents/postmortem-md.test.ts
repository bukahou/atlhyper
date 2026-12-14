import { describe, expect, it } from "vitest";
import type { Postmortem } from "@/api/postmortem";
import { postmortemMarkdown, type PostmortemMdCopy } from "./postmortem-md";

const copy: PostmortemMdCopy = {
  md: { title: "复盘：{subject}", incident: "事件 {id}，{severity}，{started} 开始", times: "四个时间", drafted: "由 {model} 起草" },
  times: { detect: "发现", notify: "通知到人", ack: "有人接手", recover: "恢复" },
  sections: { summary: "发生了什么", impact: "影响", rootCause: "根因", recovery: "怎么恢复的", improvements: "可以更好的" },
  actionItems: "后续要做的",
  owner: "负责人",
  nothing: "没有。",
  unknown: "—",
};

const p: Postmortem = {
  incidentId: "inc-1", clusterId: "c1", status: "draft", required: true, ready: true,
  times: { detectSeconds: 120, notifySeconds: null, ackSeconds: null, recoverSeconds: 780 },
  sections: { summary: "库内存超限", impact: "", rootCause: "上限太小", recovery: "调大", improvements: ["早点告警"] },
  actionItems: [{ text: "加条件", ownerUserId: 7, ownerName: "王", link: null }],
  draftedBy: { model: "m1", at: "2026-12-01T05:00:00Z" }, draftStale: false, drafting: false, draftError: "", confirmedBy: "", confirmedAt: "", updatedAt: "", groupedWith: "", linkedTo: "",
};

describe("postmortemMarkdown", () => {
  it("四个时间、各段、后续事项", () => {
    const md = postmortemMarkdown(p, { subject: "db", severity: "严重", started: "12-01 14:00", duration: (s) => `${s / 60} 分钟` }, copy);
    expect(md).toContain("# 复盘：db");
    expect(md).toContain("- 发现：2 分钟");
    expect(md).toContain("- 通知到人：—");
    expect(md).toContain("## 影响\n\n没有。");
    expect(md).toContain("- [ ] 加条件（负责人：王）");
    expect(md).toContain("_由 m1 起草_");
  });
});
