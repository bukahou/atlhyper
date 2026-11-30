"use client";

/**
 * ⌘K 面板：问 AtlHyper、跳转到页面。实体搜索（C7）在 P7 接入。
 */
import { useEffect, useMemo, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { Icon, type IconName } from "@/ui/primitives/icons";
import { paths, isNewUiPath, SETTINGS_SECTIONS } from "@/ui/paths";
import { NAV } from "./nav";

interface Item {
  key: string;
  label: string;
  hint: string;
  icon: IconName;
  href: string;
  ai?: boolean;
}

export function Palette({ onClose }: { onClose: () => void }) {
  const { t } = useI18n();
  const s = t.ui.palette;
  const can = useCan();
  const router = useRouter();
  const input = useRef<HTMLInputElement>(null);
  const [q, setQ] = useState("");
  const [cursor, setCursor] = useState(0);

  useEffect(() => {
    input.current?.focus();
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [onClose]);

  const groups = useMemo(() => {
    const ask: Item[] = can("ai.chat") ? [{ key: "ask", label: q.trim() ? q.trim() : s.askNew, hint: s.askHint, icon: "spark", href: paths.ask(), ai: true }] : [];
    const pages: Item[] = [
      ...NAV.filter((n) => n.href).map((n) => ({ key: n.key, label: t.ui.shell.nav[n.key], hint: s.page, icon: n.icon, href: n.href as string })),
      ...SETTINGS_SECTIONS.map((sec) => ({ key: `settings-${sec}`, label: `${t.ui.shell.settings} · ${t.ui.settings.sections[sec].title}`, hint: s.page, icon: "set" as IconName, href: paths.settings(sec) })),
    ];
    const needle = q.trim().toLowerCase();
    const match = (i: Item) => !needle || i.label.toLowerCase().includes(needle);
    return [
      { title: s.groupAsk, items: ask },
      { title: s.groupPages, items: pages.filter(match) },
    ].filter((g) => g.items.length > 0);
  }, [can, q, s, t]);

  const flat = groups.flatMap((g) => g.items);
  const go = (item: Item) => {
    onClose();
    if (isNewUiPath(item.href)) router.push(item.href);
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
                  <Icon name={item.icon} className={item.ai ? "ai" : undefined} />
                  {item.label}
                  <small>{item.hint}</small>
                </button>
              ))}
            </div>
          ))}
        </div>
      </div>
    </>
  );
}
