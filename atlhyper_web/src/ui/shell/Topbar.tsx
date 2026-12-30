"use client";

import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useConnectionStore } from "@/store/connectionStore";
import { signalFreshnessQuery } from "@/queries/observe-freshness";
import { ago, shortDateTime } from "@/ui/format/time";
import { fill } from "@/ui/format/template";
import { useNow } from "@/ui/hooks/useNow";
import { useUiRangeValue, UI_RANGE_PRESETS } from "@/ui/hooks/useUiRange";
import { Icon } from "@/ui/primitives/icons";
import { UiLink } from "@/ui/primitives/basic";
import { PopoverButton } from "@/ui/overlays/Popover";
import { useCurrentCrumbs } from "./crumbs";
import { EnvSwitch } from "./EnvSwitch";
import { BellPop, FreshPop, RangePop } from "./pops";
import { useIsRangeInUse } from "./range-use";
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
  const [range, setRange] = useUiRangeValue();
  // 这一页没有块跟着它走时不显示；选的范围不动，到用得上的页还是它
  const rangeInUse = useIsRangeInUse();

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
      <EnvSwitch />
      <PopoverButton className="live" content={(close, anchor) => <FreshPop anchor={anchor} onClose={close} />}>
        <i className="pulse" style={head.warn ? { color: "var(--warn-fill)" } : undefined} />
        {head.kind === "live" || head.kind === "stale"
          ? fill(head.kind === "stale" ? s.staleAgo : s.live, { ago: ago(head.at, now, t.ui.time.ago) })
          : { unknown: s.liveUnknown, never: s.liveNever, clock_ahead: s.clockAhead }[head.kind]}
      </PopoverButton>
      {rangeInUse && (
        <div className="seg" role="group" aria-label={s.range}>
          {UI_RANGE_PRESETS.map((p) => (
            <button key={p} type="button" aria-pressed={range.kind === "preset" && range.preset === p} onClick={() => setRange(p)}>
              {s.ranges[p]}
            </button>
          ))}
          <PopoverButton className={range.kind === "custom" ? "on" : ""} content={(close, anchor) => <RangePop anchor={anchor} onClose={close} />}>
            {range.kind === "custom" ? fill(s.rangeCustomValue, { from: shortDateTime(range.from, now), to: shortDateTime(range.to, now) }) : s.rangeCustom}
          </PopoverButton>
        </div>
      )}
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
