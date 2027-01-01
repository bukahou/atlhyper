"use client";

/**
 * 服务详情标题里的环境：这个服务在所选时段里有数据的环境与现在看的那个（清单与当前项都由后端给）。
 * 只有一个环境时是一个标签；有几个时是切换（每项打开那个环境的详情，页签不变）；这段时间没有链路数据时不标。
 */
import type { ServiceDetailView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { Tag, UiLink } from "@/ui/primitives/basic";
import { paths, type ServiceTab } from "@/lib/paths";

export function ServiceEnvironments({ detail, tab }: { detail: ServiceDetailView; tab: ServiceTab }) {
  const { t } = useI18n();
  const s = t.ui.services.env;
  const label = (name: string) => name || s.unlabeled;
  // 这段时间没有链路数据（清单为空）：不知道是哪个环境，不标
  if (detail.environments.length === 0) return null;
  if (detail.environments.length === 1) {
    return <Tag line>{label(detail.environments[0].name)}</Tag>;
  }
  const { namespace, name } = detail.service;
  return (
    <span className="seg" role="group" aria-label={s.switchLabel}>
      {detail.environments.map((e) => (
        <UiLink key={`env:${e.name}`} href={paths.service(namespace, name, tab, e.name)} className={e.current ? "on" : undefined}>
          {label(e.name)}
        </UiLink>
      ))}
    </span>
  );
}
