"use client";

/**
 * 新建调查页的现成问题：总览上的那一套（后端按现在有没有事给）在前，哪天都能问的几个在后。
 * 有事件时，总览那几个问的是正在进行的那一件，问出去的话里带上是哪一件。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { overviewBriefQuery } from "@/queries/insight";
import { fill } from "@/lib/format/template";
import { deviceTimeZone } from "@/lib/format/time";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import type { IconName } from "@/ui/primitives/icons";

export interface AskSuggestion {
  key: string;
  icon: IconName;
  /** 卡片上写的 */
  label: string;
  /** 没有时不写 */
  sub: string;
  /** 点了发出去的那句 */
  question: string;
}

const ICONS: Record<string, IconName> = { "ask.last_24h": "clock", "ask.slowest_service": "svc", "ask.tightest_node": "server" };

/** home 为 null = 总览那一份还在取；没有集群、没取到时是空的，只剩哪天都能问的几个。about：home 那几个问的是哪一件（只写一遍，写在它们上面） */
export function useAskSuggestions(): { about: string; home: AskSuggestion[] | null; always: AskSuggestion[] } {
  const { t } = useI18n();
  const s = t.ui.ask;
  const text = usePhraseText();
  const { clusterId } = useCurrentCluster();
  const [tz] = useState(deviceTimeZone);
  const brief = useQuery(overviewBriefQuery(clusterId, tz));
  const b = brief.data;
  const incident = b?.state === "incident" && b.incidentId ? { id: b.incidentId, subject: text(b.title) } : null;
  const home = (b?.suggestions ?? []).map((x): AskSuggestion => {
    const q = text(x);
    return incident
      ? { key: x.code, icon: "alert", label: q, sub: "", question: fill(t.ui.home.askAbout, { ...incident, q }) }
      : { key: x.code, icon: ICONS[x.code] ?? "spark", label: q, sub: s.suggestionSubs[x.code] ?? "", question: q };
  });
  return {
    about: incident ? fill(s.suggestionAbout, { subject: incident.subject }) : "",
    home: brief.isLoading ? null : home,
    always: s.suggestions.map((x) => ({ key: x.icon, icon: x.icon as IconName, label: x.q, sub: x.sub, question: x.q })),
  };
}
