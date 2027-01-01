"use client";

/**
 * 谁在用：CPU、内存、磁盘读写各一张排行，下面一整幅每个程序叠起来的图；指着图上哪一刻，排行就是那一刻的，点一下停在那里。
 * 节点与不在 K8s 里的机器同一套，各自的页取了给进来。没有权限的给锁；说不出时写为什么、该做什么。
 */
import { useMemo, useState, type ReactNode } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { MachinePrograms } from "@/api/machines";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { AreaChart } from "@/ui/charts/AreaChart";
import { useMoment } from "@/ui/charts/shared-moment";
import { fill } from "@/lib/format/template";
import { clockText, seriesCrossesDays } from "@/lib/format/time";
import { usePageRange, usePageRangeSpan } from "@/ui/hooks/usePageRange";
import { paths } from "@/lib/paths";
import { Btn, Seg } from "@/ui/primitives/basic";
import { PlainLine } from "@/ui/primitives/FoldCard";
import { Card } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { StaleMark } from "@/ui/states/Stale";
import { Tile, Tiles } from "../Tile";
import { amount, lastIsNow, spotAt, stackLayers, type Spot, type UsageList, type UsageResource } from "./usage-view";
import { UsageRank } from "./UsageRank";

const DISK = ["disk", "read", "write"] as const;
type DiskPart = (typeof DISK)[number];
type Shown = "cpu" | "memory" | "disk";
const SHOWN: Shown[] = ["cpu", "memory", "disk"];

/** 安装包里关着它的那个设置 */
const CHART_SETTING = "agent.programUsage.enabled";

interface Props {
  query: UseQueryResult<MachinePrograms>;
  /** K8s 的节点：Agent 随安装包升级，关也在安装包里关 */
  node?: boolean;
  /** 外面的机器关着时，在哪里打开 */
  turnOn?: ReactNode;
  mac?: boolean;
  /** 写在标题旁边的一句（如只留 7 天） */
  note?: string;
}

export function WhoUses({ query, node = false, turnOn, mac = false, note }: Props) {
  const { t } = useI18n();
  const s = t.ui.whoUses;
  const can = useCan()("programs.read");
  const data = query.data;
  if (!can || !data || query.isError) {
    return <Card title={s.title} className="c12"><QueryBlock query={query} need="programs.read">{() => null}</QueryBlock></Card>;
  }
  if (data.state !== "ok") {
    const old = data.state === "agent_old" || data.state === "station_old";
    const why = fill(node && (data.state === "agent_old" || data.state === "off") ? s.states[`${data.state}_node`] : s.states[data.state], { setting: CHART_SETTING });
    const action = old ? <Btn small href={paths.settings("clusters")}>{s.update}</Btn> : data.state === "off" && turnOn;
    return <Card className="c12"><PlainLine title={s.title} action={action}>{why}</PlainLine></Card>;
  }
  return <Usage data={data} mac={mac} note={note} />;
}

function Usage({ data, mac, note }: { data: MachinePrograms; mac: boolean; note?: string }) {
  const { t } = useI18n();
  const s = t.ui.whoUses;
  const { at, hold } = useMoment();
  const { range } = usePageRange();
  const [part, setPart] = useState<DiskPart>("disk");
  const [shown, setShown] = useState<Shown>("cpu");
  const listOf = (resource: UsageResource) => data.lists.find((l) => l.resource === resource);
  const lists = { cpu: listOf("cpu"), memory: listOf("memory"), disk: listOf(part) };
  const whole = range.kind === "custom"; // 自己选的一段多半不到现在：没有指着图时写整段的平均
  const spot = (list: UsageList): Spot => (at !== null ? spotAt(list, at) : whole ? "whole" : list.times.length > 0 ? list.times.length - 1 : "none");
  const first = data.lists[0];
  const withDate = seriesCrossesDays([Date.parse(data.start), Date.parse(data.end)]);
  const clock = (time: number) => clockText(time, withDate);
  const when = at !== null
    ? fill(!first || spotAt(first, at) === "none" ? s.nothingThen : s.then, { time: clock(at) })
    : whole ? s.average : !first || lastIsNow(first, data.end) ? s.now : fill(s.last, { time: clock(Date.parse(first.times.at(-1) ?? data.end)) });
  const drawn = lists[shown];
  return (
    <div className="c12 mg use">
      <header className="use-hd">
        <h2>{s.title}</h2>
        {note && <span>{note}</span>}
        <span aria-live="polite">{when}</span>
        {at !== null && hold && <button type="button" className="ed-link" onClick={() => hold(null)}>{whole ? s.backAverage : s.backNow}</button>}
      </header>
      <StaleMark signal="metrics">
        <Tiles className="ranks">
          {SHOWN.map((key) => {
            const list = lists[key];
            const parts = key === "disk" && list && <Seg label={s.parts.label} value={part} onChange={setPart} options={DISK.map((value) => ({ value, label: s.parts[value] }))} />;
            return list
              ? <UsageRank key={key} title={s.most[key]} aside={parts} list={list} spot={spot(list)} />
              : <Tile key={key} className="use-rank" title={s.most[key]}><p>{mac && key === "disk" ? s.noDiskOnMac : s.notCounted[key]}</p></Tile>;
          })}
        </Tiles>
        {drawn && <UsageStack list={drawn} shown={shown} shows={SHOWN.filter((key) => lists[key])} onShow={setShown} />}
      </StaleMark>
    </div>
  );
}

function UsageStack({ list, shown, shows, onShow }: { list: UsageList; shown: Shown; shows: Shown[]; onShow: (key: Shown) => void }) {
  const { t } = useI18n();
  const s = t.ui.whoUses;
  const span = usePageRangeSpan();
  const layers = useMemo(() => stackLayers(list), [list]);
  return (
    <Tile className="plot use-stack" title={s.each[list.resource]} aside={shows.length > 1 && <Seg label={s.parts.label} value={shown} onChange={onShow} options={shows.map((value) => ({ value, label: s.shows[value] }))} />}>
      <p className="lg"><span className="wrapc">{s.hint}</span></p>
      <AreaChart layers={layers} label={s.each[list.resource]} format={(v) => amount(list.resource, v)} scale={list.resource === "cpu" ? undefined : "binary"} span={span} height={220} empty={t.ui.states.loading} />
    </Tile>
  );
}
