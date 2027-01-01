"use client";

/**
 * 选中的入口：目标窗口与查看窗口的读数各纳入了几个后端（后端给数、原因码与口径）。没有缺的后端、或后端不知道（旧版 Agent）时没有这一行（这是读数的附注，不是数据卡片）。耗时只分很少几档的入口另有一行，说 P95 是估的。
 */
import type { DomainSLOV2 } from "@/types/slo";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { environmentLink } from "@/ui/environment/links";
import { UiLink } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { useIdentity } from "@/ui/identity/useIdentity";
import { coverageNote, nothingRead } from "@/ui/slo/coverage";

export function CoverageNotes({ domain, windowName }: { domain: DomainSLOV2; windowName: string }) {
  const { t, language } = useI18n();
  const c = t.ui.slo.coverage;
  const identify = useIdentity();
  const nameOf = (ref: { name: string; namespace?: string }) => identify(ref).short;
  const notes = [
    { key: "target", cov: domain.targetCoverage, text: coverageNote(domain.targetCoverage, fill(c.scopeTarget, { days: domain.target.windowDays }), c, nameOf) },
    { key: "view", cov: domain.coverage, text: coverageNote(domain.coverage, windowName, c, nameOf) },
  ].filter((n) => n.text !== "" && !(n.key === "view" && nothingRead(domain.targetCoverage))); // 目标窗口里都没有读到过的，短的那一段不用再说一遍
  return (
    <>
      {notes.map((n) => (
        <p key={n.key} className={`c12 ${n.cov?.basis === "observed_backends" && !nothingRead(n.cov) ? "mnote warn" : "mnote"}`} style={{ margin: "0 0 6px" }}>
          <Icon name="alert" />
          <span>{n.text}</span>
        </p>
      ))}
      {(domain.targetSummary?.p95Estimated || domain.summary?.p95Estimated) && (
        <p className="c12 mnote" style={{ margin: "0 0 6px" }}>
          <Icon name="alert" />
          <span>
            {t.ui.slo.estimated.note} <UiLink href={environmentLink("ingress", language)}>{t.ui.slo.estimated.how}</UiLink>
          </span>
        </p>
      )}
    </>
  );
}
