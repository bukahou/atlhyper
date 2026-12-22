"use client";

import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useConnectionStore } from "@/store/connectionStore";
import { signalFreshnessQuery } from "@/queries/observe-freshness";
import { ago, shortDateTime } from "@/ui/format/time";
import { fill } from "@/ui/format/template";
import { useNow } from "@/ui/hooks/useNow";
import { useUiRange, UI_RANGE_PRESETS } from "@/ui/hooks/useUiRange";
import { Icon } from "@/ui/primitives/icons";
import { UiLink } from "@/ui/primitives/basic";
import { PopoverButton } from "@/ui/overlays/Popover";
import { useCurrentCrumbs } from "./crumbs";
import { BellPop, FreshPop, RangePop } from "./pops";
import { useRangeLockReason } from "./range-lock";
import { headlineView } from "./freshness-view";

export function Topbar({ onMenu, onPalette }: { onMenu: () => void; onPalette: () => void }) {
  const { t } = useI18n();
  const s = t.ui.shell;
  const crumbs = useCurrentCrumbs();
  const { clusterId } = useCurrentCluster();
  const now = useNow(5_000);
  const fresh = useQuery(signalFreshnessQuery(clusterId));
  const down = useConnectionStore((st) => st.down);
  // 顶栏这一项由后端给（以 K8s 快照为准），按状态码选说法；取不到时是更新状态未知
  const head = headlineView(fresh.isError || down, fresh.data);
  const [range, setRange] = useUiRange();
  // 这一页用不上顶栏的时间范围时禁用（原因由页面给，悬停可见）；选的范围不动，离开这一页即恢复
  const lock = useRangeLockReason();

  return (
    <>
      <button className="icbtn menu-btn" type="button" aria-label={s.menu} title={s.menu} onClick={onMenu}>
        <Icon name="menu" />
      </button>
      <div className="crumb">
        <span className="crumb-cluster">{clusterId}</span>
        {crumbs.map((c, i) => (
          <span key={i} style={{ display: "contents" }}>
            <span className="crumb-sep">/</span>
            {i === crumbs.length - 1 || !c.href ? <b title={c.label}>{c.label}</b> : <UiLink href={c.href}>{c.label}</UiLink>}
          </span>
        ))}
      </div>
      <PopoverButton className="live" content={(close, anchor) => <FreshPop anchor={anchor} onClose={close} />}>
        <i className="pulse" style={head.warn ? { color: "var(--warn)" } : undefined} />
        {head.kind === "live" || head.kind === "stale"
          ? fill(head.kind === "stale" ? s.staleAgo : s.live, { ago: ago(head.at, now, t.ui.time.ago) })
          : { unknown: s.liveUnknown, never: s.liveNever, clock_ahead: s.clockAhead }[head.kind]}
      </PopoverButton>
      <div className={`seg${lock ? " off" : ""}`} role="group" aria-label={s.range} aria-disabled={lock ? true : undefined} title={lock ?? undefined}>
        {UI_RANGE_PRESETS.map((p) => (
          <button key={p} type="button" aria-pressed={!lock && range.kind === "preset" && range.preset === p} aria-disabled={lock ? true : undefined} onClick={lock ? undefined : () => setRange(p)}>
            {s.ranges[p]}
          </button>
        ))}
        {lock ? (
          <button type="button" aria-disabled>
            {s.rangeCustom}
          </button>
        ) : (
          <PopoverButton className={range.kind === "custom" ? "on" : ""} content={(close, anchor) => <RangePop anchor={anchor} onClose={close} />}>
            {range.kind === "custom" ? fill(s.rangeCustomValue, { from: shortDateTime(range.from, now), to: shortDateTime(range.to, now) }) : s.rangeCustom}
          </PopoverButton>
        )}
      </div>
      <button className="kbtn" type="button" onClick={onPalette}>
        <Icon name="search" />
        <span>{s.searchOrAsk}</span>
        <kbd>⌘K</kbd>
      </button>
      <PopoverButton className="icbtn" ariaLabel={s.notifications} title={s.notifications} content={(close, anchor) => <BellPop anchor={anchor} onClose={close} />}>
        <Icon name="bell" />
      </PopoverButton>
    </>
  );
}
