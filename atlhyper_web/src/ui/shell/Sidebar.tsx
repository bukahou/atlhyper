"use client";

/**
 * 侧栏：品牌、集群切换、问 AtlHyper、分组的导航（事件带进行中的个数）、调查列表、设计规范（只在开发构建里）、设置、账号。
 */
import { Fragment } from "react";
import { usePathname } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useAuthStore } from "@/store/authStore";
import { clusterListQuery } from "@/queries/session";
import { incidentStatsQuery } from "@/queries/aiops";
import { conversationListQuery } from "@/queries/ai-chat";
import { fill } from "@/lib/format/template";
import { Icon } from "@/ui/primitives/icons";
import { Btn, Dot, UiLink } from "@/ui/primitives/basic";
import { PopoverButton } from "@/ui/overlays/Popover";
import { paths } from "@/lib/paths";
import { useLoginHref } from "@/ui/hooks/useLoginHref";
import { useAccessPendingText } from "@/ui/states/Connection";
import { clusterLabel } from "./cluster-label";
import { currentNav, NAV } from "./nav";
import { ClusterPop, UserPop } from "./pops";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { useLockText } from "@/ui/hooks/useLockText";

export const SHOW_KIT = process.env.NODE_ENV !== "production";


export function Brand() {
  return (
    <UiLink href={paths.root()} className="brand">
      <svg viewBox="0 0 24 24" aria-hidden="true">
        <rect width="24" height="24" rx="6.5" style={{ fill: "var(--fg)" }} />
        <path d="M6.5 17.5 12 6l5.5 11.5M9 13h6" fill="none" style={{ stroke: "var(--bg)" }} strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
      AtlHyper
    </UiLink>
  );
}

export function Sidebar() {
  const loginHref = useLoginHref();
  const { t } = useI18n();
  const s = t.ui.shell;
  const can = useCan();
  const pathname = usePathname();
  const user = useAuthStore((st) => st.user);
  const { clusterId } = useCurrentCluster();
  const clusters = useQuery(clusterListQuery());
  const current = clusters.data?.find((c) => c.clusterId === clusterId);
  const label = clusterLabel({ clusterId, list: clusters.data, failed: clusters.isError });
  const stats = useQuery(incidentStatsQuery(clusterId));
  const active = stats.data?.activeIncidents ?? 0;
  const canChat = can("ai.chat");
  const askLock = useLockText("ai.chat", "do");
  const ready = useSessionReady();
  const accessPending = useAccessPendingText();
  const threads = useQuery(conversationListQuery(canChat));
  const here = currentNav(pathname);
  const inSettings = pathname?.startsWith(paths.settingsRoot()) ?? false;

  return (
    <>
      <Brand />
      <PopoverButton className="cluster" content={(close, anchor) => <ClusterPop anchor={anchor} onClose={close} />}>
        <Dot tone={current ? (current.status === "online" ? (active > 0 ? "crit" : "ok") : "") : ""} />
        <span>
          {"clusterId" in label ? label.clusterId : { loading: "…", unknown: t.ui.states.connection.clusterUnknown, none: s.noCluster }[label.kind]}
          {label.kind === "awaiting" && <small>{t.ui.states.connection.clusterAwaiting}</small>}
          {current && <small>{fill(s.clusterCounts, { nodes: current.nodeCount, pods: current.podCount })}</small>}
        </span>
        <Icon name="updown" />
      </PopoverButton>

      <UiLink href={paths.ask()} className={`ask-btn${pathname === paths.ask() ? " on" : ""}`}>
        <Icon name="spark" />
        {s.ask}
      </UiLink>
      <nav className="nav" aria-label={s.navLabel}>
        {NAV.map((group) => (
          <Fragment key={group.key}>
            {group.key && <div className="nav-grp">{s.navGroups[group.key]}</div>}
            {group.items.map((item) => (
              <UiLink key={item.key} href={item.href} className={item.key === here ? "on" : undefined}>
                <Icon name={item.icon} />
                {s.nav[item.key]}
                {item.key === "incidents" && (active > 0 ? <em>{active}</em> : stats.isError && !stats.data && <em className="mut2" title={s.activeUnknown} aria-label={s.activeUnknown}>?</em>)}
              </UiLink>
            ))}
          </Fragment>
        ))}
      </nav>

      <div className="grp">
        {s.threads}
        {canChat && <UiLink href={paths.ask()}>{s.newThread}</UiLink>}
      </div>
      <nav className="nav threads" aria-label={s.threads}>
        {canChat && threads.isError && !threads.data ? (
          <span className="nav-note"><LoadFailed query={threads} line what={s.threadsFailed} /></span>
        ) : canChat ? (
          (threads.data?.conversations ?? []).slice(0, 3).map((c) => (
            <UiLink key={c.id} href={paths.askConversation(String(c.id))}>
              <Icon name="spark" />
              <span className="th-title" title={c.title}>{c.title}</span>
            </UiLink>
          ))
        ) : !ready ? (
          // 权限还没取到：先不说「等级不够」
          <span className="nav-note" aria-busy="true">
            <span>{accessPending}</span>
          </span>
        ) : user ? (
          // 已登录但等级不够：不指向登录页，说明要找管理员
          <span className="nav-note">
            <Icon name="lock" />
            <span>
              {fill(s.askNeedsLevel, { need: askLock.need })}
              <small>{askLock.hint}</small>
            </span>
          </span>
        ) : (
          <UiLink href={loginHref}>
            <Icon name="lock" />
            <span>
              {fill(s.askNeedsLevel, { need: askLock.need })}
              <small>{askLock.hint}</small>
            </span>
          </UiLink>
        )}
      </nav>

      <div className="side-foot">
        <nav className="nav">
          {SHOW_KIT && (
            <UiLink href={paths.kit()} title={s.devOnly}>
              <Icon name="info" />
              {s.kit}
              <em className="devtag">{s.devOnly}</em>
            </UiLink>
          )}
          <UiLink href={paths.settings()} className={inSettings ? "on" : undefined}>
            <Icon name="set" />
            {s.settings}
          </UiLink>
        </nav>
        {user ? (
          <PopoverButton className="user" content={(close, anchor) => <UserPop anchor={anchor} onClose={close} />}>
            <i>{user.name.slice(0, 1)}</i>
            <span>
              {user.name}
              <small>{t.ui.levels.names[(user.role as 0 | 1 | 2 | 3) ?? 0]}</small>
            </span>
            <Icon name="updown" />
          </PopoverButton>
        ) : (
          <div className="user">
            <PopoverButton className="user in" content={(close, anchor) => <UserPop anchor={anchor} onClose={close} />}>
              <i className="guest">{s.guestMark}</i>
              <span>
                {t.ui.levels.guest}
                <small>{s.notLoggedIn}</small>
              </span>
            </PopoverButton>
            <Btn small href={loginHref}>{t.ui.common.login}</Btn>
          </div>
        )}
      </div>
    </>
  );
}
