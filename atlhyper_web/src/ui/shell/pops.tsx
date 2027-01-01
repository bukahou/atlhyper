"use client";

/**
 * 顶栏与侧栏的五个下拉：切换集群、数据有多新、自定义时间、最近的通知、账号。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { LANGUAGE_NAMES, LANGUAGES } from "@/i18n/language-preference";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useAuthStore } from "@/store/authStore";
import { useClusterStore } from "@/store/clusterStore";
import { clusterListQuery } from "@/queries/session";
import { signalFreshnessQuery } from "@/queries/observe-freshness";
import { clusterClockView, signalRowView } from "./freshness-view";
import { notifyDeliveriesQuery } from "@/queries/notify";
import { fill } from "@/lib/format/template";
import { ago, shortDateTime } from "@/lib/format/time";
import { clusterClockText, silentServicesText } from "./fresh-text";
import { intakeLines } from "./intake-text";
import { useNow } from "@/ui/hooks/useNow";
import { customRangeValue, startsBeforeEarliest, uiRangeStore, uiRangeWindow } from "@/ui/hooks/useUiRange";
import { useUiTheme } from "@/ui/theme";
import { Dot, Seg, UiLink } from "@/ui/primitives/basic";
import { Field } from "@/ui/primitives/layout";
import { Popover } from "@/ui/overlays/Popover";
import { Locked } from "@/ui/states/Locked";
import { paths } from "@/lib/paths";
import { useLoginHref } from "@/ui/hooks/useLoginHref";
import { useDeliveryTitle } from "@/ui/settings/delivery-title";
import { useShownRange } from "./useShownRange";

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
  const clock = clusterClockView(fresh.isError, fresh.data);
  const noTelemetry = !fresh.isError && !!fresh.data?.signals.some((x) => x.status === "not_installed");
  return (
    <Popover anchor={anchor} onClose={onClose}>
      <h3>{s.freshTitle}</h3>
      {/* 请求失败时还留着上一次的结果：先说清楚，各信号与采集那几行都说未知 */}
      {fresh.isError && <p className="xs warn">{s.freshFailed}</p>}
      {clock && <p className="xs warn">{clusterClockText(clock, s, t.ui.incidents.duration)}</p>}
      {(fresh.data?.signals ?? []).map((sig) => {
        const row = signalRowView(fresh.isError, sig);
        return (
          <div className="pr" key={sig.signal}>
            <span>
              <Dot tone={row.warn ? "warn" : row.kind === "not_installed" ? "" : "ok"} />
              {s.signals[sig.signal]}
            </span>
            <em>
              {row.kind === "unknown" ? s.signalUnknown : row.kind === "not_installed" ? s.notInstalled : row.kind === "clock_ahead" ? s.clockAhead : row.kind === "ago" ? ago(row.at, now, agoText) : row.kind === "unreadable" ? t.observeFailure.unavailable : s.freshNever}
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
            <Dot tone={fresh.isError ? "warn" : noTelemetry ? "" : fresh.data.collectorHealthy ? "ok" : "crit"} />
            {s.collector}
          </span>
          <em>{fresh.isError ? s.collectorUnknown : noTelemetry ? s.notInstalled : fresh.data.collectorHealthy ? s.collectorUp : s.collectorDown}</em>
        </div>
      )}
      {/* 请求失败时不拿上一次的结果说 */}
      {!fresh.isError && intakeLines(fresh.data?.intake ?? null, now, s).map((line) => <p key={line} className="xs warn">{line}</p>)}
      <p className="xs mut2">{s.freshHint}</p>
    </Popover>
  );
}

const toLocalInput = (d: Date) => {
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
};


export function RangePop({ anchor, onClose }: PopProps) {
  const { t } = useI18n();
  const s = t.ui.pops;
  const { range, longest } = useShownRange();
  // 打开时先填顶栏现在的时间窗
  const [to, setTo] = useState(() => toLocalInput(new Date(uiRangeWindow(range, Date.now())[1])));
  const [from, setFrom] = useState(() => toLocalInput(new Date(uiRangeWindow(range, Date.now())[0])));
  // 「昨天 / 上周同一时段」：把顶栏现在的时间窗整段往前挪
  const shift = (days: number) => {
    const [a, b] = uiRangeWindow(range, Date.now());
    setFrom(toLocalInput(new Date(a - days * 86400_000)));
    setTo(toLocalInput(new Date(b - days * 86400_000)));
  };
  // 历史最长给 1 年（顶栏最长的那一档）
  const [yearFrom, yearTo] = uiRangeWindow({ kind: "preset", preset: "1y" }, 0);
  const tooLong = Date.parse(to) - Date.parse(from) > yearTo - yearFrom;
  const valid = from !== "" && to !== "" && new Date(from) < new Date(to) && !tooLong;
  // 开始早于最早的数据（后端给）：说清楚前面一截会是空的；看得了更早的页由图自己写从哪一刻起有数
  const { clusterId } = useCurrentCluster();
  const now = useNow(60_000);
  const freshness = useQuery(signalFreshnessQuery(clusterId)).data;
  const earliestAt = freshness?.earliestAt;
  const beforeEarliest = valid && !(longest && freshness?.earliestReason === "expired") && startsBeforeEarliest({ kind: "custom", from: new Date(from).toISOString(), to: new Date(to).toISOString() }, earliestAt, now.getTime());
  return (
    <Popover anchor={anchor} onClose={onClose}>
      <h3>{s.rangeTitle}</h3>
      <div className="pform">
        <Field label={s.rangeFrom}><input className="input" type="datetime-local" value={from} onChange={(e) => setFrom(e.target.value)} /></Field>
        <Field label={s.rangeTo}><input className="input" type="datetime-local" value={to} onChange={(e) => setTo(e.target.value)} /></Field>
      </div>
      <div className="chips">
        <button type="button" className="chip" onClick={() => shift(1)}>{s.rangeYesterday}</button>
        <button type="button" className="chip" onClick={() => shift(7)}>{s.rangeLastWeek}</button>
      </div>
      {tooLong && <p className="xs mut2">{s.rangeTooLong}</p>}
      {beforeEarliest && earliestAt && <p className="xs mut2">{fill(s.rangeBeforeEarliest[freshness.earliestReason] ?? "", { time: shortDateTime(earliestAt, now) })}</p>}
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
      <h3>{user ? `${user.name} · ${t.ui.levels.names[(user.role as 0 | 1 | 2 | 3) ?? 0]}` : `${t.ui.levels.guest} · ${t.ui.shell.notLoggedIn}`}</h3>
      <div className="pr">
        <span>{s.language}</span>
        <Seg label={s.language} value={language} onChange={setLanguage} options={LANGUAGES.map((value) => ({ value, label: LANGUAGE_NAMES[value] }))} />
      </div>
      <div className="pr">
        <span>{s.theme}</span>
        <Seg label={s.theme} value={theme} onChange={setTheme} options={[{ value: "dark", label: s.dark }, { value: "light", label: s.light }]} />
      </div>
      {user ? (
        <>
          <UiLink className="pl" href={paths.account()} onClick={onClose}>{s.account}</UiLink>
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
