"use client";

/** 写一套数据库、缓存：图标、全名、是哪一种 */
import type { MiddlewareSystem } from "@/api/middleware";
import { useI18n } from "@/i18n/context";
import { OtherTile } from "@/ui/identity/Tile";
import { systemName } from "./texts";

export function SystemName({ s }: { s: MiddlewareSystem }) {
  const { t } = useI18n();
  const name = systemName(s, t.ui.middleware);
  return (
    <span className="svc" title={name}>
      <OtherTile mark={s.mark} small />
      <span className="svc-name"><b>{name}</b></span>
      <small className="mw-kind">{s.kindLabel}</small>
    </span>
  );
}
