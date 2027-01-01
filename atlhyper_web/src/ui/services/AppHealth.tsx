"use client";

/** 一个应用好不好，一句话：都正常、谁不正常、几个不正常。总览的应用与服务清单的一块共用；几个、什么颜色由后端给 */
import type { ServiceApp } from "@/api/observe-services";
import type { HomeApp } from "@/api/overview";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { useIdentity } from "@/ui/identity/useIdentity";
import { Dot } from "@/ui/primitives/basic";

export const inTrouble = (x: { status: { tone: string } }) => x.status.tone === "crit" || x.status.tone === "warn";

export function AppHealth({ app: a }: { app: Pick<HomeApp | ServiceApp, "tone" | "troubled" | "unknown" | "services"> }) {
  const { t } = useI18n();
  const h = t.ui.home.apps;
  const identify = useIdentity();
  const bad = a.services.find(inTrouble);
  const text = a.troubled === 1 && bad ? fill(h.one, { name: identify(bad).short }) : a.troubled > 0 ? fill(h.troubled, { n: a.troubled }) : a.tone === "unknown" ? h.unknown : h.fine;
  return (
    <span className={`home-st ${a.tone}`} title={a.unknown > 0 && a.tone !== "unknown" ? fill(h.unsure, { n: a.unknown }) : undefined}>
      <Dot tone={a.tone === "unknown" ? "" : a.tone} />
      {text}
    </span>
  );
}
