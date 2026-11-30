"use client";

/**
 * /next 的首页。总览在 P3 做出来；这一期先列出已经做好的页面，方便在 dev 上验收。
 */
import { useI18n } from "@/i18n/context";
import { AiLine, PageHeader } from "@/ui/primitives/layout";
import { UiLink } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { paths, SETTINGS_SECTIONS } from "@/ui/paths";
import { useCrumbs } from "@/ui/shell/crumbs";
import { SHOW_KIT } from "@/ui/shell/Sidebar";

export default function NextHome() {
  const { t } = useI18n();
  const s = t.ui.preview;
  useCrumbs([{ label: s.crumb }]);
  return (
    <main className="content">
      <PageHeader className="c12" title={s.title} desc={s.desc} />
      <AiLine className="c12">{s.line}</AiLine>
      <section className="card c12">
        <header className="card-hd"><h2>{s.ready}</h2></header>
        <div className="card-bd sug-grid">
          {SETTINGS_SECTIONS.map((sec) => (
            <UiLink key={sec} className="sug" href={paths.settings(sec)}>
              <Icon name="set" />
              <b>{t.ui.settings.sections[sec].title}</b>
              <span>{t.ui.settings.sections[sec].desc}</span>
            </UiLink>
          ))}
          <UiLink className="sug" href={paths.login()}>
            <Icon name="user" />
            <b>{s.login}</b>
            <span>{s.loginDesc}</span>
          </UiLink>
          {SHOW_KIT && (
            <UiLink className="sug" href={paths.kit()}>
              <Icon name="info" />
              <b>{t.ui.shell.kit}</b>
              <span>{s.kitDesc}</span>
            </UiLink>
          )}
        </div>
      </section>
    </main>
  );
}
