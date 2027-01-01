"use client";

/**
 * ⌘K 面板：问 AtlHyper（带上输入的话）、对象（后端搜索，C7）、跳转到页面。
 * 输入的字正好是某一页的名字时默认选中那一页，对上某个对象的名字时选那个对象，否则选「问 AtlHyper」；上下键挑过之后按挑的那一个。
 */
import { ObjectTile } from "@/ui/identity/ObjectTile";
import { objectName } from "@/lib/incident/object-name";
import { useEffect, useMemo, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import type { SearchHit } from "@/api/search";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useDebouncedValue } from "@/hooks/useDebouncedValue";
import { MAX_SEARCH_QUERY, searchQuery } from "@/queries/search";
import { setAskDraft } from "@/ui/ask/pending";
import { Icon, type IconName } from "@/ui/primitives/icons";
import { paths, isInternalPath, SETTINGS_SECTIONS } from "@/lib/paths";
import { NAV } from "./nav";
import { useEscapeLayer } from "@/ui/overlays/useEscapeLayer";
import { useFocusScope } from "@/ui/overlays/useFocusScope";
import { defaultHit, defaultPage, hitHref, hitIcon, hitSubtitle } from "./search-hits";
import { fill } from "@/lib/format/template";

interface Item {
  key: string;
  label: string;
  hint: string;
  icon: IconName;
  href: string;
  ai?: boolean;
  tone?: string;
  /** 是一个服务时：前面画它自己的图标 */
  service?: { namespace: string; name: string };
  /** 页面的几种叫法 */
  names?: string[];
}

const hitKey = (h: SearchHit) => `hit-${h.kind}-${h.entity.resourceKind}-${h.entity.namespace}-${h.entity.name}-${h.entity.id}`;

export function Palette({ onClose }: { onClose: () => void }) {
  const { t } = useI18n();
  const s = t.ui.palette;
  const router = useRouter();
  const box = useRef<HTMLDivElement>(null);
  const [q, setQ] = useState("");
  /** 上下键挑的那一项；没挑过为 null（按默认的） */
  const [picked, setPicked] = useState<string | null>(null);
  /** 搜索结果还没回来就按了回车：等结果回来再决定去哪 */
  const [enterPending, setEnterPending] = useState(false);
  const { clusterId } = useCurrentCluster();
  const needleForSearch = useDebouncedValue(q.trim(), 200);
  const found = useQuery(searchQuery(clusterId, needleForSearch));

  useEscapeLayer(onClose);
  useFocusScope(box, { first: "input" });

  const { groups, byPage } = useMemo(() => {
    // 没有 ai.chat 也列出：提问页会显示锁与提示（⛔ 整组藏掉）
    const ask: Item[] = [{ key: "ask", label: q.trim() ? q.trim() : s.askNew, hint: s.askHint, icon: "spark", href: paths.ask(), ai: true }];
    const pods = t.ui.infra.node.pods;
    const label = {
      state: (st: string) => t.ui.incidents.state[st] ?? st,
      kind: (k: string) => t.ui.incidents.subjectType[k] ?? k,
      podStatus: (reason: string, phase: string) => (reason && pods.reasons[reason]) || pods.phases[phase] || phase,
    };
    const entities: Item[] =
      q.trim() && found.data
        ? found.data.hits.map((h) => ({ key: hitKey(h), label: objectName(h.subtitle.params.subjectType ?? "", h.label, t.ui.what), hint: hitSubtitle(h, s.subtitle, label), icon: hitIcon(h), href: hitHref(h), tone: h.tone, ...(h.kind === "service" ? { service: h.entity } : {}) }))
        : [];
    const pages: Item[] = [
      ...NAV.flatMap((g) => g.items).map((n) => ({ key: n.key, label: t.ui.shell.nav[n.key], hint: s.page, icon: n.icon, href: n.href })),
      { key: "environment", label: t.ui.environment.title, hint: s.page, icon: "check", href: paths.environment() },
      { key: "settings", label: t.ui.shell.settings, hint: s.page, icon: "set", href: paths.settings() },
      ...SETTINGS_SECTIONS.map((sec) => {
        const title = t.ui.settings.sections[sec].title;
        return { key: `settings-${sec}`, label: `${t.ui.shell.settings} · ${title}`, names: [title], hint: s.page, icon: "set" as IconName, href: paths.settings(sec) };
      }),
    ];
    const byPage = defaultPage(q, pages.map((p) => ({ key: p.key, names: [p.label, ...(p.names ?? [])] })));
    const needle = q.trim().toLowerCase();
    const match = (i: Item) => !needle || i.label.toLowerCase().includes(needle);
    const objects = { title: s.groupEntities, items: entities };
    const pageGroup = { title: s.groupPages, items: [...pages.filter((p) => p.key === byPage), ...pages.filter((p) => p.key !== byPage && match(p))] };
    // 输入的正好是页面的名字：那一页紧跟在「问 AtlHyper」下面，按一下上键就是提问
    const groups = [{ title: s.groupAsk, items: ask }, ...(byPage ? [pageGroup, objects] : [objects, pageGroup])].filter((g) => g.items.length > 0);
    return { groups, byPage };
  }, [q, s, t, found.data]);

  const flat = groups.flatMap((g) => g.items);
  const byName = q.trim() && found.data ? defaultHit(q, found.data.hits) : null;
  const wanted = picked ?? byPage ?? (byName ? hitKey(byName) : null);
  const cursor = Math.max(0, flat.findIndex((i) => i.key === wanted));
  const move = (step: number) => setPicked(flat[Math.min(flat.length - 1, Math.max(0, cursor + step))]?.key ?? null);
  // 这个词的搜索结果到了没有（不用搜的、搜不出来的、已经对上页面的也算）：没到时不知道有没有同名的对象
  const settled = byPage !== null || q.trim() === "" || q.trim().length > MAX_SEARCH_QUERY || clusterId === "" || (needleForSearch === q.trim() && !found.isPlaceholderData && !found.isPending);
  const go = (item: Item) => {
    onClose();
    if (item.ai && q.trim()) setAskDraft(q.trim()); // 带上输入的那句，调查页接着用
    if (isInternalPath(item.href)) router.push(item.href);
    else window.location.href = item.href;
  };
  const enter = () => {
    const item = flat[cursor];
    if (item) go(item);
  };
  const enterRef = useRef(enter);
  useEffect(() => {
    enterRef.current = enter;
  });
  useEffect(() => {
    if (enterPending && settled) enterRef.current();
  }, [enterPending, settled]);

  return (
    <>
      <div className="scrim" onClick={onClose} />
      <div ref={box} tabIndex={-1} className="palette" role="dialog" aria-modal="true" aria-label={t.ui.shell.searchOrAsk}>
        <form
          className="ask"
          onSubmit={(e) => {
            e.preventDefault();
            if (picked === null && !settled) setEnterPending(true);
            else enter();
          }}
        >
          <label className="ask-box">
            <Icon name="search" />
            <input
              type="text"
              value={q}
              placeholder={s.placeholder}
              autoComplete="off"
              onChange={(e) => {
                setQ(e.target.value);
                setPicked(null);
                setEnterPending(false);
              }}
              onKeyDown={(e) => {
                if (e.key === "ArrowDown") move(1);
                if (e.key === "ArrowUp") move(-1);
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
                  {item.service ? <ObjectTile kind="service" {...item.service} otherwise={<Icon name={item.icon} />} /> : <Icon name={item.icon} className={item.ai ? "ai" : item.tone || undefined} />}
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
