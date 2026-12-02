"use client";

/**
 * ⌘K 面板：问 AtlHyper（带上输入的话）、对象（后端搜索，C7）、跳转到页面。
 */
import { useEffect, useMemo, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useDebouncedValue } from "@/hooks/useDebouncedValue";
import { MAX_SEARCH_QUERY, searchQuery } from "@/queries/search";
import { setAskDraft } from "@/ui/ask/pending";
import { Icon, type IconName } from "@/ui/primitives/icons";
import { paths, isInternalPath, SETTINGS_SECTIONS } from "@/ui/paths";
import { NAV } from "./nav";
import { useEscapeLayer } from "@/ui/overlays/useEscapeLayer";
import { hitHref, hitIcon, hitSubtitle } from "./search-hits";
import { fill } from "@/ui/format/template";

interface Item {
  key: string;
  label: string;
  hint: string;
  icon: IconName;
  href: string;
  ai?: boolean;
  tone?: string;
}

export function Palette({ onClose }: { onClose: () => void }) {
  const { t } = useI18n();
  const s = t.ui.palette;
  const can = useCan();
  const router = useRouter();
  const input = useRef<HTMLInputElement>(null);
  const [q, setQ] = useState("");
  const [cursor, setCursor] = useState(0);
  const { clusterId } = useCurrentCluster();
  const needleForSearch = useDebouncedValue(q.trim(), 200);
  const found = useQuery(searchQuery(clusterId, needleForSearch));

  useEscapeLayer(onClose);
  useEffect(() => {
    input.current?.focus();
  }, []);

  const groups = useMemo(() => {
    const ask: Item[] = can("ai.chat") ? [{ key: "ask", label: q.trim() ? q.trim() : s.askNew, hint: s.askHint, icon: "spark", href: paths.ask(), ai: true }] : [];
    const pods = t.ui.infra.node.pods;
    const label = {
      state: (st: string) => t.ui.incidents.state[st] ?? st,
      kind: (k: string) => t.ui.incidents.subjectType[k] ?? k,
      podStatus: (reason: string, phase: string) => (reason && pods.reasons[reason]) || pods.phases[phase] || phase,
    };
    const entities: Item[] =
      q.trim() && found.data
        ? found.data.hits.map((h) => ({ key: `hit-${h.kind}-${h.entity.resourceKind}-${h.entity.namespace}-${h.entity.name}-${h.entity.id}`, label: h.label, hint: hitSubtitle(h, s.subtitle, label), icon: hitIcon(h), href: hitHref(h), tone: h.tone }))
        : [];
    const pages: Item[] = [
      ...NAV.filter((n) => n.href).map((n) => ({ key: n.key, label: t.ui.shell.nav[n.key], hint: s.page, icon: n.icon, href: n.href as string })),
      ...SETTINGS_SECTIONS.map((sec) => ({ key: `settings-${sec}`, label: `${t.ui.shell.settings} · ${t.ui.settings.sections[sec].title}`, hint: s.page, icon: "set" as IconName, href: paths.settings(sec) })),
    ];
    const needle = q.trim().toLowerCase();
    const match = (i: Item) => !needle || i.label.toLowerCase().includes(needle);
    return [
      { title: s.groupAsk, items: ask },
      { title: s.groupEntities, items: entities },
      { title: s.groupPages, items: pages.filter(match) },
    ].filter((g) => g.items.length > 0);
  }, [can, q, s, t, found.data]);

  const flat = groups.flatMap((g) => g.items);
  const go = (item: Item) => {
    onClose();
    if (item.ai && q.trim()) setAskDraft(q.trim()); // 带上输入的那句，调查页接着用
    if (isInternalPath(item.href)) router.push(item.href);
    else window.location.href = item.href;
  };

  return (
    <>
      <div className="scrim" onClick={onClose} />
      <div className="palette" role="dialog" aria-modal="true" aria-label={t.ui.shell.searchOrAsk}>
        <form
          className="ask"
          onSubmit={(e) => {
            e.preventDefault();
            const item = flat[cursor];
            if (item) go(item);
          }}
        >
          <label className="ask-box">
            <Icon name="search" />
            <input
              ref={input}
              type="text"
              value={q}
              placeholder={s.placeholder}
              autoComplete="off"
              onChange={(e) => {
                setQ(e.target.value);
                setCursor(0);
              }}
              onKeyDown={(e) => {
                if (e.key === "ArrowDown") setCursor((c) => Math.min(flat.length - 1, c + 1));
                if (e.key === "ArrowUp") setCursor((c) => Math.max(0, c - 1));
              }}
            />
          </label>
        </form>
        <div className="pal-list">
          {groups.map((g) => (
            <div key={g.title}>
              <div className="pal-grp">{g.title}</div>
              {g.items.map((item) => (
                <button key={item.key} type="button" className={flat[cursor] === item ? "on" : undefined} onClick={() => go(item)}>
                  <Icon name={item.icon} className={item.ai ? "ai" : item.tone || undefined} />
                  {item.label}
                  <small>{item.hint}</small>
                </button>
              ))}
            </div>
          ))}
          {q.trim() && found.isFetching && !found.data && <div className="pal-grp">{s.searching}</div>}
          {q.trim() && found.isError && <div className="pal-grp">{s.searchFailed}</div>}
          {q.trim() && found.data && found.data.hits.length === 0 && <div className="pal-grp">{s.searchNone}</div>}
          {needleForSearch.length > MAX_SEARCH_QUERY && <div className="pal-grp">{s.searchTooLong}</div>}
          {q.trim() && found.data?.truncated && <div className="pal-grp">{s.more}</div>}
          {q.trim() && found.data && found.data.unavailable.length > 0 && (
            <div className="pal-grp">{fill(s.searchPartial, { what: found.data.unavailable.map((u) => s.searchSources[u] ?? u).join(" / ") })}</div>
          )}
        </div>
      </div>
    </>
  );
}
