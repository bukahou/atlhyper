"use client";

/**
 * 机器上的脚本：systemd 定时器自己就有，cron 的要在前面加 atlhyper-run。系统自带的收起来，失败了的才和客户自己的排在一起。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { MachineDetail, MachineScript } from "@/api/machines";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import type { Translations } from "@/types/i18n";
import { ALLOW_USER_COMMAND, RUN_PREFIX } from "@/lib/machine-command";
import { fill, fillCount } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { durationLabel } from "@/lib/incident/format";
import { ItemMenu } from "@/ui/machines/ItemMenu";
import { scriptState, scriptUsual } from "@/ui/machines/script-text";
import { Tag, UiLink } from "@/ui/primitives/basic";
import { CopyLine } from "@/ui/primitives/CopyLine";
import { Card, CardBody } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { paths } from "@/lib/paths";

export function ScriptsCard({ query }: { query: UseQueryResult<MachineDetail> }) {
  const { t } = useI18n();
  const s = t.ui.machines.scripts;
  const counts = query.data?.machine.scripts;
  const aside = counts
    ? [fillCount(s.count, counts.own), counts.failed > 0 ? fill(s.failed, { n: counts.failed }) : "", counts.late > 0 ? fill(s.late, { n: counts.late }) : ""].filter(Boolean).join(" · ")
    : "";
  return (
    <Card id="scripts" title={s.title} className="c12" aside={aside ? <span>{aside}</span> : undefined}>
      <QueryBlock query={query}>
        {(d) => (
          <>
            <Scripts machine={d.machine} list={d.scripts.filter((x) => !x.builtin || x.state === "failed")} />
            <ScriptsMore detail={d} />
          </>
        )}
      </QueryBlock>
    </Card>
  );
}

/** 一个自己的脚本都没有时的那一句 */
export const noScriptsText = (m: MachineDetail["machine"], t: Translations, canManage: boolean) => {
  const s = t.ui.machines.scripts;
  return !m.oldInstall ? s.empty : canManage ? s.oldInstall : s.oldInstallAsk;
};

/** 系统自带的（没出事的不占表里的一行）、怎么把自己的脚本写进来 */
export function ScriptsMore({ detail: d }: { detail: MachineDetail }) {
  const { t } = useI18n();
  const s = t.ui.machines.scripts;
  const builtin = d.scripts.filter((x) => x.builtin && x.state !== "failed");
  return (
    <CardBody>
      {builtin.length > 0 && (
        <details className="ed-more">
          <summary>{fillCount(s.builtin, builtin.length)}</summary>
          <Scripts machine={d.machine} list={builtin} />
        </details>
      )}
      <p className="sm mut">{s.how}</p>
      <CopyLine text={RUN_PREFIX} failed={t.ui.machines.install.copyFailed} />
      <p className="sm mut">{s.howUser}</p>
      <CopyLine text={ALLOW_USER_COMMAND} failed={t.ui.machines.install.copyFailed} />
    </CardBody>
  );
}

function Scripts({ machine: m, list }: { machine: MachineDetail["machine"]; list: MachineScript[] }) {
  const { t } = useI18n();
  const s = t.ui.machines.scripts;
  const now = useNow();
  const can = useCan();
  const canManage = can("clusters.manage");
  // 定时器跑的是同名的 .service，系统日志按它记；cron 的没有自己的单元
  const hasLogs = (x: MachineScript) => x.kind === "timer" && m.collect.logs !== "off" && can("pod.logs.read");
  return (
    <Table
      label={s.title}
      columns={[
        { key: "script", header: s.cols.script, width: "minmax(150px,1.4fr)", wrap: true },
        { key: "how", header: s.cols.how, width: "minmax(110px,1fr)" },
        { key: "last", header: s.cols.last, width: "minmax(96px,auto)" },
        { key: "took", header: s.cols.took, width: "minmax(70px,auto)" },
        { key: "usual", header: s.cols.usual, width: "minmax(150px,1.2fr)" },
        { key: "state", header: s.cols.state, width: "minmax(130px,auto)", align: "right" },
        ...(canManage ? [{ key: "more", header: s.cols.more, width: "40px", align: "right" as const }] : []),
      ]}
      rows={list.map((x) => {
        const state = scriptState(x, now, t);
        return {
          key: `${x.kind}/${x.name}/${x.user}`,
          note: s.judging[x.judging] || undefined,
          cells: {
            script: (
              <span className="row wrap">
                {hasLogs(x) ? <UiLink className="mono brk" title={s.openLogs} href={paths.machineLogs(m.name, { source: "journal", origin: `${x.name}.service` })}>{x.name}</UiLink> : <span className="mono brk">{x.name}</span>}
                {x.user !== "" && x.user !== "root" && <Tag line>{fill(s.asUser, { user: x.user })}</Tag>}
                {x.builtin && x.state === "failed" && <Tag line>{s.builtinTag}</Tag>}
                {x.quiet && <Tag line>{s.quiet}</Tag>}
              </span>
            ),
            how: <span className="mut2">{s.kind[x.kind]}</span>,
            last: <span className="num">{shortDateTime(x.lastStartAt, now) || t.ui.machines.noReading}</span>,
            took: <span className="num">{x.seconds === null ? t.ui.machines.noReading : durationLabel(x.seconds, t.ui.incidents.duration)}</span>,
            usual: <span className="mut2">{scriptUsual(x, t) || t.ui.machines.noReading}</span>,
            state: <Tag tone={state.tone === "ok" ? "" : state.tone}>{state.text}</Tag>,
            more: canManage ? <ItemMenu machineId={m.id} item={{ kind: x.kind, name: x.name, user: x.user, quiet: x.quiet }} /> : null,
          },
        };
      })}
    />
  );
}
