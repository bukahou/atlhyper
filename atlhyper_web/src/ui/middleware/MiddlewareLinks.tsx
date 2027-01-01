"use client";

/** 别处说到的数据库是中间件里的哪几套，点过去看它自己的状态。只从链路里看到的没有名字，写「看它怎样」 */
import type { MiddlewareRef } from "@/api/middleware";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { UiLink } from "@/ui/primitives/basic";
import { systemName } from "./texts";

export function MiddlewareLinks({ refs }: { refs: MiddlewareRef[] }) {
  const { t } = useI18n();
  const s = t.ui.middleware;
  return refs.map((r, i) => (
    <span key={r.id}>
      {i > 0 && t.ui.join.list}
      <UiLink href={paths.middleware(r.id)}>{r.name ? fill(s.open, { kind: r.kindLabel, name: systemName(r, s) }) : fill(s.openTraced, { kind: r.kindLabel })} →</UiLink>
    </span>
  ));
}
