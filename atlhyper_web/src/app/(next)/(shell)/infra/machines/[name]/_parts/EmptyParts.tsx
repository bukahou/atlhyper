"use client";

/** 没有内容的几块（没有选要收、没有 Docker、没有自己的脚本）合在一张卡里，各一行：说清为什么没有，要改收什么的后面跟着按钮，脚本怎么写进来点开看 */
import type { MachineDetail } from "@/api/machines";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { lackNames } from "@/ui/machines/collect-text";
import { ChangeCollect } from "@/ui/machines/ChangeCollect";
import { FoldLine, PlainLine } from "@/ui/primitives/FoldCard";
import { Card } from "@/ui/primitives/layout";
import { notReceivingText } from "./AppsCard";
import { noScriptsText, ScriptsMore } from "./ScriptsCard";

/** 哪几块没有内容。看不到 Docker 了（gone）是出了事，不算 */
export function emptyParts({ machine: m, apps, scripts, containers }: MachineDetail) {
  return {
    apps: apps.services.length === 0 && apps.drops.length === 0 && (!m.collect.apps || !apps.receiver),
    scripts: scripts.every((x) => x.builtin && x.state !== "failed"),
    containers: containers.length === 0 && m.docker !== "gone",
  };
}

/** said：最上面的提醒里已经说过看不到 Docker 的原因，不再说一遍 */
export function EmptyParts({ detail, dockerSaid }: { detail: MachineDetail; dockerSaid: boolean }) {
  const { t } = useI18n();
  const s = t.ui.machines;
  const canManage = useCan()("clusters.manage");
  const m = detail.machine;
  const empty = emptyParts(detail);
  const containers = empty.containers && !dockerSaid;
  if (m.lacks.why === "mac") {
    return (
      <Card className="c12 fold-list">
        <PlainLine id="mac-collect" title={s.collect.mac.collectTitle}>{fill(s.collect.mac.collectLine, { what: lackNames(m.lacks.collect, t) })}</PlainLine>
        <PlainLine id="mac-measures" title={s.collect.mac.measuresTitle}>{fill(s.collect.mac.judged, { what: lackNames(m.lacks.measures, t) })}</PlainLine>
      </Card>
    );
  }
  if (!empty.apps && !empty.scripts && !containers) return null;
  return (
    <Card className="c12 fold-list">
      {empty.scripts && (
        <FoldLine id="scripts" title={s.scripts.title} summary={<span>{noScriptsText(m, t, canManage)}</span>}>
          <ScriptsMore detail={detail} />
        </FoldLine>
      )}
      {empty.apps && (
        <PlainLine id="apps" title={s.apps.title} action={!m.collect.apps && <ChangeCollect machine={m} />}>
          {notReceivingText(m, t)}
        </PlainLine>
      )}
      {containers && (
        <PlainLine id="containers" title={s.containers.title} action={m.docker === "off" && <ChangeCollect machine={m} />}>
          {s.containers.line[m.docker] || s.containers.empty}
        </PlainLine>
      )}
    </Card>
  );
}
