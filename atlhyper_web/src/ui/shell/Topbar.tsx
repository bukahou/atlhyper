"use client";

import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { signalFreshnessQuery } from "@/queries/observe-freshness";
import { ago } from "@/ui/format/time";
import { fill } from "@/ui/format/template";
import { useNow } from "@/ui/hooks/useNow";
import { useUiRange, UI_RANGE_PRESETS } from "@/ui/hooks/useUiRange";
import { Icon } from "@/ui/primitives/icons";
import { UiLink } from "@/ui/primitives/basic";
import { PopoverButton } from "@/ui/overlays/Popover";
import { useCurrentCrumbs } from "./crumbs";
import { BellPop, FreshPop, RangePop } from "./pops";

export function Topbar({ onMenu, onPalette }: { onMenu: () => void; onPalette: () => void }) {
  const { t } = useI18n();
  const s = t.ui.shell;
  const crumbs = useCurrentCrumbs();
  const { clusterId } = useCurrentCluster();
  const now = useNow(5_000);
  const fresh = useQuery(signalFreshnessQuery(clusterId));
  const newest = (fresh.data?.signals ?? []).map((x) => x.lastDataAt).filter(Boolean).sort().at(-1);
  const stale = fresh.data ? !fresh.data.collectorHealthy : false;
  const [range, setRange] = useUiRange();

  return (
    <>
      <button className="icbtn menu-btn" type="button" aria-label={s.menu} onClick={onMenu}>
        <Icon name="menu" />
      </button>
      <div className="crumb">
        <span className="crumb-cluster">{clusterId}</span>
        {crumbs.map((c, i) => (
          <span key={i} style={{ display: "contents" }}>
            <span className="crumb-sep">/</span>
            {i === crumbs.length - 1 || !c.href ? <b>{c.label}</b> : <UiLink href={c.href}>{c.label}</UiLink>}
          </span>
        ))}
      </div>
      <PopoverButton className="live" content={(close, anchor) => <FreshPop anchor={anchor} onClose={close} />}>
        <i className="pulse" style={stale ? { color: "var(--warn)" } : undefined} />
        {stale ? s.stale : newest ? fill(s.live, { ago: ago(newest, now, t.ui.time.ago) }) : s.liveUnknown}
      </PopoverButton>
      <div className="seg" role="group" aria-label={s.range}>
        {UI_RANGE_PRESETS.map((p) => (
          <button key={p} type="button" aria-pressed={range.kind === "preset" && range.preset === p} onClick={() => setRange(p)}>
            {s.ranges[p]}
          </button>
        ))}
        <PopoverButton className={range.kind === "custom" ? "on" : ""} content={(close, anchor) => <RangePop anchor={anchor} onClose={close} />}>
          {s.rangeCustom}
        </PopoverButton>
      </div>
      <button className="kbtn" type="button" onClick={onPalette}>
        <Icon name="search" />
        <span>{s.searchOrAsk}</span>
        <kbd>⌘K</kbd>
      </button>
      <PopoverButton className="icbtn" ariaLabel={s.notifications} content={(close, anchor) => <BellPop anchor={anchor} onClose={close} />}>
        <Icon name="bell" />
      </PopoverButton>
    </>
  );
}
