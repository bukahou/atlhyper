"use client";

/** 404：说清楚是地址不存在，给两个出口 */
import { useI18n } from "@/i18n/context";
import { Btn } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { paths } from "@/ui/paths";

export function NotFoundView() {
  const { t } = useI18n();
  const n = t.ui.notFound;
  return (
    <main className="c12 login">
      <section className="card pad">
        <h1>{n.title}</h1>
        <p className="mut sm">{n.desc}</p>
        <div className="row wrap">
          <Btn variant="primary" href={paths.home()}>
            <Icon name="home" />
            {n.home}
          </Btn>
          <Btn href={paths.root()}>{n.newUi}</Btn>
        </div>
      </section>
    </main>
  );
}
