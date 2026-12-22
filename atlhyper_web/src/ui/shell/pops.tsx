"use client";

/**
 * 顶栏与侧栏的五个下拉：切换集群、数据有多新、自定义时间、最近的通知、账号。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useAuthStore } from "@/store/authStore";
import { useClusterStore } from "@/store/clusterStore";
import { clusterListQuery } from "@/queries/session";
import { signalFreshnessQuery } from "@/queries/observe-freshness";
import { signalRowView } from "./freshness-view";
import { notifyDeliveriesQuery } from "@/queries/notify";
import { fill } from "@/ui/format/template";
import { ago, shortDateTime } from "@/ui/format/time";
import { silentServicesText } from "./fresh-text";
import { useNow } from "@/ui/hooks/useNow";
import { customRangeValue, uiRangeStore, uiRangeWindow, useUiRange } from "@/ui/hooks/useUiRange";
import { usePathname } from "next/navigation";
import { incidentDetailQuery } from "@/queries/aiops";
import { useUiTheme } from "@/ui/theme";
import { Dot, Seg, UiLink } from "@/ui/primitives/basic";
import { Field } from "@/ui/primitives/layout";
import { Popover } from "@/ui/overlays/Popover";
import { Locked } from "@/ui/states/Locked";
import { paths } from "@/ui/paths";
import { useLoginHref } from "@/ui/hooks/useLoginHref";
import { useDeliveryTitle } from "@/ui/settings/delivery-title";

type PopProps = { anchor: HTMLElement | null; onClose: () => void };

export function ClusterPop({ anchor, onClose }: PopProps) {
  const { t } = useI18n();
  const s = t.ui.pops;
  const now = useNow();
  const { clusterId } = useCurrentCluster();
  const setCurrent = useClusterStore((st) => st.setCurrentCluster);
  const clusters = useQuery(clusterListQuery());
  const can = useCan();
  return (
    <Popover anchor={anchor} onClose={onClose}>
      <h3>{s.clusterTitle}</h3>
      {(clusters.data ?? []).map((c) => (
        <button
          key={c.clusterId}
          type="button"
          className="pi"
          onClick={() => {
            setCurrent(c.clusterId);
            onClose();
          }}
        >
          <Dot tone={c.status === "online" ? "ok" : ""} />
          <span>
            <b>{c.clusterId}</b>
            <small>
              {c.status === "online"
                ? fill(s.clusterOnline, { nodes: c.nodeCount })
                : fill(s.clusterOffline, { time: shortDateTime(c.lastSeen, now) })}
              {c.clusterId === clusterId ? ` · ${s.clusterCurrent}` : ""}
            </small>
          </span>
        </button>
      ))}
      {clusters.data?.length === 0 && <p className="xs mut2">{s.clusterNone}</p>}
      {/* 列表没取到：不说没有集群 */}
      {!clusters.data && clusters.isError && <p className="xs warn">{t.ui.states.connection.clusterUnknown}</p>}
      {/* 管理入口要 clusters.manage；没有的人不给链接（进去也只是演示数据） */}
      {can("clusters.manage") && <UiLink className="pl" href={paths.settings("clusters")} onClick={onClose}>{s.clusterManage}</UiLink>}
    </Popover>
  );
}

export function FreshPop({ anchor, onClose }: PopProps) {
  const { t } = useI18n();
  const s = t.ui.pops;
  const now = useNow(5_000);
  const { clusterId } = useCurrentCluster();
  const fresh = useQuery(signalFreshnessQuery(clusterId));
  const agoText = t.ui.time.ago;
  return (
    <Popover anchor={anchor} onClose={onClose}>
      <h3>{s.freshTitle}</h3>
      {/* 请求失败时还留着上一次的结果：先说清楚，各信号与采集那几行都说未知 */}
      {fresh.isError && <p className="xs warn">{s.freshFailed}</p>}
      {(fresh.data?.signals ?? []).map((sig) => {
        const row = signalRowView(fresh.isError, sig);
        return (
          <div className="pr" key={sig.signal}>
            <span>
              <Dot tone={row.warn ? "warn" : "ok"} />
              {s.signals[sig.signal]}
            </span>
            <em>
              {row.kind === "unknown" ? s.signalUnknown : row.kind === "clock_ahead" ? s.clockAhead : row.kind === "ago" ? ago(row.at, now, agoText) : s.freshNever}
              {row.kind !== "unknown" && row.note && ` · ${row.note === "quiet" ? s.quiet : s.logsSilent}`}
            </em>
            {/* 日志整体还在来、但有服务超过它平时最长的空档没来（后端判）；请求失败时不说 */}
            {row.kind !== "unknown" && sig.silentServices && sig.silentServices.length > 0 && (
              <small className="xs warn brk" style={{ flexBasis: "100%" }}>
                {silentServicesText(sig.silentServices, now, s, agoText, t.ui.incidents.duration)}
              </small>
            )}
          </div>
        );
      })}
      {fresh.data && (
        <div className="pr">
          <span>
            <Dot tone={fresh.isError ? "warn" : fresh.data.collectorHealthy ? "ok" : "crit"} />
            {s.collector}
          </span>
          <em>{fresh.isError ? s.collectorUnknown : fresh.data.collectorHealthy ? s.collectorUp : s.collectorDown}</em>
        </div>
      )}
      <p className="xs mut2">{s.freshHint}</p>
    </Popover>
  );
}

const toLocalInput = (d: Date) => {
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
};


/** 在事件页时取这个事件（地址 /incidents/{id}；其它页为空串） */
function useCurrentIncidentId(): string {
  const pathname = usePathname() ?? "";
  const m = /^\/incidents\/([^/]+)\/?$/.exec(pathname);
  return m ? decodeURIComponent(m[1]) : "";
}

export function RangePop({ anchor, onClose }: PopProps) {
  const { t } = useI18n();
  const s = t.ui.pops;
  const [range] = useUiRange();
  // 打开时先填顶栏现在的时间窗
  const [to, setTo] = useState(() => toLocalInput(new Date(uiRangeWindow(range, Date.now())[1])));
  const [from, setFrom] = useState(() => toLocalInput(new Date(uiRangeWindow(range, Date.now())[0])));
  // 「昨天 / 上周同一时段」：把顶栏现在的时间窗整段往前挪
  const shift = (days: number) => {
    const [a, b] = uiRangeWindow(range, Date.now());
    setFrom(toLocalInput(new Date(a - days * 86400_000)));
    setTo(toLocalInput(new Date(b - days * 86400_000)));
  };
  // 「事发前后 30 分钟」：只在事件页出现，取这个事件的开始时间（详情页已取过，走缓存）
  const incidentId = useCurrentIncidentId();
  const incident = useQuery(incidentDetailQuery(incidentId));
  const startedAt = incident.data?.startedAt;
  const around = (iso: string) => {
    const at = Date.parse(iso);
    setFrom(toLocalInput(new Date(at - 1800_000)));
    setTo(toLocalInput(new Date(at + 1800_000)));
  };
  const valid = from !== "" && to !== "" && new Date(from) < new Date(to);
  // 开始早于数据还留着的最早时间（后端给）：说清楚前面一截会是空的
  const { clusterId } = useCurrentCluster();
  const earliestAt = useQuery(signalFreshnessQuery(clusterId)).data?.earliestAt;
  const beforeRetention = valid && earliestAt != null && new Date(from).getTime() < Date.parse(earliestAt);
  return (
    <Popover anchor={anchor} onClose={onClose}>
      <h3>{s.rangeTitle}</h3>
      <div className="pform">
        <Field label={s.rangeFrom}><input className="input" type="datetime-local" value={from} onChange={(e) => setFrom(e.target.value)} /></Field>
        <Field label={s.rangeTo}><input className="input" type="datetime-local" value={to} onChange={(e) => setTo(e.target.value)} /></Field>
      </div>
      <div className="chips">
        {startedAt && <button type="button" className="chip" onClick={() => around(startedAt)}>{s.rangeAroundIncident}</button>}
        <button type="button" className="chip" onClick={() => shift(1)}>{s.rangeYesterday}</button>
        <button type="button" className="chip" onClick={() => shift(7)}>{s.rangeLastWeek}</button>
      </div>
      {beforeRetention && earliestAt && <p className="xs mut2">{fill(s.rangeBeforeRetention, { time: shortDateTime(earliestAt, new Date()) })}</p>}
      <button
        type="button"
        className="btn sm primary"
        disabled={!valid}
        onClick={() => {
          uiRangeStore.set(customRangeValue(new Date(from).toISOString(), new Date(to).toISOString()));
          toast(s.rangeApplied);
          onClose();
        }}
      >
        {s.rangeApply}
      </button>
    </Popover>
  );
}

export function BellPop({ anchor, onClose }: PopProps) {
  const { t } = useI18n();
  const titleOf = useDeliveryTitle();
  const s = t.ui.pops;
  const now = useNow();
  const can = useCan();
  const allowed = can("notify.manage");
  const deliveries = useQuery(notifyDeliveriesQuery({ status: "", limit: 3, offset: 0 }, allowed));
  return (
    <Popover anchor={anchor} onClose={onClose}>
      <h3>{s.bellTitle}</h3>
      {!allowed ? (
        <Locked need="notify.manage" />
      ) : (
        <>
          {(deliveries.data?.items ?? []).map((d) => (
            <div className="pi" key={d.id}>
              <Dot tone={d.status === "failed" || d.status === "abandoned" ? "warn" : ""} />
              <span>
                <b>{d.incidentId ? <UiLink href={paths.incident(d.incidentId)} onClick={onClose} title={s.bellOpen}>{titleOf(d)}</UiLink> : titleOf(d)}</b>
                <small>{fill(s.bellItem, { time: shortDateTime(d.createdAt, now), receiver: d.receiverName })}</small>
              </span>
            </div>
          ))}
          {deliveries.data?.items.length === 0 && <p className="xs mut2">{s.bellEmpty}</p>}
          <UiLink className="pl" href={paths.notify("sent")} onClick={onClose}>{s.bellSettings}</UiLink>
        </>
      )}
    </Popover>
  );
}

export function UserPop({ anchor, onClose }: PopProps) {
  const loginHref = useLoginHref();
  const { t, language, setLanguage } = useI18n();
  const s = t.ui.pops;
  const { theme, setTheme } = useUiTheme();
  const user = useAuthStore((st) => st.user);
  const logout = useAuthStore((st) => st.logout);
  return (
    <Popover anchor={anchor} onClose={onClose}>
      <h3>{user ? `${user.displayName || user.username} · ${t.ui.levels.names[(user.role as 0 | 1 | 2 | 3) ?? 0]}` : `${t.ui.levels.guest} · ${t.ui.shell.notLoggedIn}`}</h3>
      <div className="pr">
        <span>{s.language}</span>
        <Seg label={s.language} value={language} onChange={setLanguage} options={[{ value: "zh", label: "中文" }, { value: "ja", label: "日本語" }]} />
      </div>
      <div className="pr">
        <span>{s.theme}</span>
        <Seg label={s.theme} value={theme} onChange={setTheme} options={[{ value: "dark", label: s.dark }, { value: "light", label: s.light }]} />
      </div>
      {user ? (
        <>
          <UiLink className="pl" href={paths.settings("members")} onClick={onClose}>{s.members}</UiLink>
          <button
            type="button"
            className="pl"
            onClick={() => {
              onClose();
              // 服务端作废这次登录之后才算退出；作废不了时登录仍有效，照实说
              logout().then(
                () => toast(s.loggedOut),
                () => toast.error(s.logoutFailed),
              );
            }}
          >
            {s.logout}
          </button>
        </>
      ) : (
        <UiLink className="pl" href={loginHref} onClick={onClose}>{s.loginLink}</UiLink>
      )}
    </Popover>
  );
}
