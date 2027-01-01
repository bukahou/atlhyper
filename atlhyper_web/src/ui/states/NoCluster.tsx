"use client";

/**
 * 一个集群都还没接：说下一步做什么。能登记的人给去登记的按钮，其余的人写明要谁来登记。
 * 按集群取数的页整页只写这一句（见 needsCluster），不让每一块各说一遍、数字空转。
 */
import { useCan } from "@/hooks/useCan";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useI18n } from "@/i18n/context";
import { useLockText } from "@/ui/hooks/useLockText";
import { useLoginHref } from "@/ui/hooks/useLoginHref";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { Btn } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";

export function NoCluster() {
  const { t } = useI18n();
  const s = t.ui.states;
  const ready = useSessionReady();
  const allowed = useCan()("clusters.manage");
  const lock = useLockText("clusters.manage", "do");
  const loginHref = useLoginHref();
  return (
    <div className="lock">
      <Icon name="server" />
      <b>{s.noClusterTitle}</b>
      <span>{s.noClusterDesc}</span>
      {allowed ? (
        <Btn small variant="primary" href={paths.settings("clusters")}>{s.goRegister}</Btn>
      ) : (
        ready && (
          <>
            <span>{fill(s.registerNeeds, { need: lock.need, hint: lock.hint })}</span>
            {!lock.loggedIn && <Btn small href={loginHref}>{t.ui.common.login}</Btn>}
          </>
        )
      )}
    </div>
  );
}

/** 整页：还没接集群时代替按集群取数的那一页 */
export function NoClusterPage() {
  return (
    <main className="content">
      <section className="card c12">
        <div className="card-bd"><NoCluster /></div>
      </section>
    </main>
  );
}
