"use client";

/**
 * 设置各页的框架：左侧设置导航 + 右侧页头与内容；没权限时顶上一条「演示数据」横幅（权限模型：纯管理页整页演示数据）。
 */
import type { ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useSessionReady } from "@/hooks/useSessionReady";
import type { Permission } from "@/types/auth";
import { Icon, type IconName } from "@/ui/primitives/icons";
import { PageHeader } from "@/ui/primitives/layout";
import { Skeleton, UiLink } from "@/ui/primitives/basic";
import { paths, SETTINGS_SECTIONS, type SettingsSection } from "@/ui/paths";
import { useLoginHref } from "@/ui/hooks/useLoginHref";
import { useCrumbs } from "@/ui/shell/crumbs";

const ICONS: Record<SettingsSection, IconName> = {
  notify: "bell", ai: "spark", members: "users", clusters: "server", github: "graph", audit: "list", about: "info",
};

/** 这一页显示真实数据还是演示数据；会话没就绪前两者都不显示（避免先闪演示数据） */
export function useSettingsMode(perm: Permission): "loading" | "real" | "demo" {
  const ready = useSessionReady();
  const can = useCan();
  if (!ready) return "loading";
  return can(perm) ? "real" : "demo";
}

export function SettingsFrame({ section, mode, actions, children }: { section: SettingsSection; mode: "loading" | "real" | "demo"; actions?: ReactNode; children: ReactNode }) {
  const loginHref = useLoginHref();
  const { t } = useI18n();
  const s = t.ui.settings;
  useCrumbs([{ label: s.title, href: paths.settings() }, { label: s.sections[section].title }]);
  return (
    <>
      {mode === "demo" && (
        <div className="banner">
          <Icon name="alert" />
          <span>{t.ui.states.demoBanner}</span>
          <UiLink href={loginHref}>{t.ui.common.login}</UiLink>
        </div>
      )}
      <main className="content">
        <nav className="card c3 kinds setnav" aria-label={s.title}>
          <h3>{s.title}</h3>
          {SETTINGS_SECTIONS.map((sec) => (
            <UiLink key={sec} href={paths.settings(sec)} className={sec === section ? "on" : undefined}>
              <span>
                <Icon name={ICONS[sec]} />
                {s.sections[sec].title}
              </span>
            </UiLink>
          ))}
        </nav>
        <div className="col c9">
          <PageHeader title={s.sections[section].title} desc={s.sections[section].desc} actions={mode === "loading" ? undefined : actions} />
          {mode === "loading" ? (
            <section className="card pad">
              <Skeleton width="40%" />
              <Skeleton />
              <Skeleton width="80%" />
            </section>
          ) : (
            children
          )}
        </div>
      </main>
    </>
  );
}
