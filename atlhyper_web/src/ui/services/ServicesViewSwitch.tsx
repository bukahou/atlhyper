"use client";

/**
 * 服务清单页的视图切换：列表 / 依赖图 / 接入体检（三个视图同在服务清单下，不另开导航项）。
 */
import { useI18n } from "@/i18n/context";
import { UiLink } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { paths } from "@/lib/paths";

export type ServicesView = "list" | "map" | "conformance";

export function ServicesViewSwitch({ current }: { current: ServicesView }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const views = [
    { view: "list", href: paths.services(), icon: "list", label: s.list },
    { view: "map", href: paths.serviceMap(), icon: "graph", label: s.map },
    { view: "conformance", href: paths.serviceConformance(), icon: "check", label: t.ui.conformance.tab },
  ] as const;
  return (
    <span className="seg">
      {views.map((v) => (
        <UiLink key={v.view} href={v.href} className={v.view === current ? "on" : undefined}>
          <Icon name={v.icon} />
          {v.label}
        </UiLink>
      ))}
    </span>
  );
}
