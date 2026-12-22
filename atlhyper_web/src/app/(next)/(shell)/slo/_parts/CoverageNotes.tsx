"use client";

/**
 * 选中的入口：目标窗口与查看窗口的读数各纳入了几个后端（后端给数、原因码与口径）。没有缺的后端、或后端不知道（旧版 Agent）时没有这一行（这是读数的附注，不是数据卡片）。
 */
import type { DomainSLOV2 } from "@/types/slo";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { Icon } from "@/ui/primitives/icons";
import { coverageNote } from "@/ui/slo/coverage";

export function CoverageNotes({ domain, windowName }: { domain: DomainSLOV2; windowName: string }) {
  const { t } = useI18n();
  const c = t.ui.slo.coverage;
  const notes = [
    { key: "target", cov: domain.targetCoverage, text: coverageNote(domain.targetCoverage, fill(c.scopeTarget, { days: domain.target.windowDays }), c) },
    { key: "view", cov: domain.coverage, text: coverageNote(domain.coverage, windowName, c) },
  ].filter((n) => n.text !== "");
  return (
    <>
      {notes.map((n) => (
        <p key={n.key} className={`c12 ${n.cov?.basis === "observed_backends" ? "mnote warn" : "mnote"}`} style={{ margin: "0 0 6px" }}>
          <Icon name="alert" />
          <span>{n.text}</span>
        </p>
      ))}
    </>
  );
}
