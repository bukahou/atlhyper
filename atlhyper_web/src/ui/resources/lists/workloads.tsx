"use client";

/**
 * 工作负载五类的清单：Deployment、StatefulSet、DaemonSet、Job、CronJob。状态与结果都由后端给代码。
 */
import { useQuery } from "@tanstack/react-query";
import type { DeploymentItem } from "@/types/cluster";
import type { DaemonSetListItem, StatefulSetListItem } from "@/api/workload";
import type { JobItem } from "@/api/job";
import type { CronJobItem } from "@/api/cronjob";
import { useI18n } from "@/i18n/context";
import { cronJobListQuery, daemonSetListQuery, jobListQuery, statefulSetListQuery } from "@/queries/cluster-workload";
import { deploymentListQuery } from "@/queries/cluster-lists";
import { ago, shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Tag } from "@/ui/primitives/basic";
import { durationText } from "../change-text";
import { KindTable, toneOf, type KindFilter } from "../KindTable";

type Props = { clusterId: string; filter: KindFilter };

const NAME = { key: "name", width: "minmax(150px,1.3fr)" } as const;
const NS = { key: "namespace", width: "120px" } as const;
const mono = (v: string) => <span className="mono clip" title={v || undefined}>{v || "—"}</span>;
const mut = (v: string) => <span className="mut2">{v}</span>;

function useText() {
  const { t } = useI18n();
  const s = t.ui.resources;
  const now = useNow(30_000);
  const since = (iso: string) => ago(iso, now, t.ui.time.ago) || s.none;
  const duration = (sec: number | null) => durationText(sec, s);
  /** 将来的时刻（如定时任务的下一次）：按设备时区的短格式 */
  const at = (iso: string) => shortDateTime(iso, new Date(now));
  return { s, since, duration, at };
}

export function DeploymentList({ clusterId, filter }: Props) {
  const { s, since } = useText();
  const query = useQuery(deploymentListQuery(clusterId));
  return (
    <KindTable<DeploymentItem>
      kind="deployment"
      title={s.kinds.deployment}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { ...NS, header: s.cols.namespace },
        { key: "ready", header: s.cols.ready, width: "64px", align: "right" },
        { key: "image", header: s.cols.image, width: "minmax(170px,1.6fr)" },
        { key: "updated", header: s.cols.updated, width: "88px", align: "right" },
        { key: "status", header: "", width: "minmax(80px,auto)", align: "right" },
      ]}
      toRow={(d) => ({
        key: `${d.namespace}/${d.name}`,
        ref: { namespace: d.namespace, name: d.name },
        name: d.name,
        service: true,
        tone: toneOf(d.status.tone),
        cells: { namespace: mut(d.namespace), ready: <span className="num">{d.readyText}</span>, image: <span className="mono clip" title={d.image || undefined}>{d.imageText || "—"}</span>, updated: since(d.updatedAt), status: <Tag tone={d.status.code === "ready" ? "" : toneOf(d.status.tone)}>{s.workload[d.status.code] ?? d.status.code}</Tag> },
      })}
    />
  );
}

export function StatefulSetList({ clusterId, filter }: Props) {
  const { s } = useText();
  const query = useQuery(statefulSetListQuery(clusterId));
  return (
    <KindTable<StatefulSetListItem>
      kind="statefulset"
      title={s.kinds.statefulset}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { ...NS, header: s.cols.namespace },
        { key: "ready", header: s.cols.ready, width: "64px", align: "right" },
        { key: "image", header: s.cols.image, width: "minmax(170px,1.6fr)" },
        { key: "storage", header: s.cols.storage, width: "minmax(100px,1fr)" },
        { key: "status", header: "", width: "minmax(80px,auto)", align: "right" },
      ]}
      toRow={(d) => ({
        key: `${d.namespace}/${d.name}`,
        ref: { namespace: d.namespace, name: d.name },
        name: d.name,
        service: true,
        tone: toneOf(d.status.tone),
        cells: { namespace: mut(d.namespace), ready: <span className="num">{d.readyText}</span>, image: <span className="mono clip" title={d.image || undefined}>{d.imageText || "—"}</span>, storage: d.storage || s.none, status: <Tag tone={d.status.code === "ready" ? "" : toneOf(d.status.tone)}>{s.workload[d.status.code] ?? d.status.code}</Tag> },
      })}
    />
  );
}

export function DaemonSetList({ clusterId, filter }: Props) {
  const { s } = useText();
  const query = useQuery(daemonSetListQuery(clusterId));
  return (
    <KindTable<DaemonSetListItem>
      kind="daemonset"
      title={s.kinds.daemonset}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { ...NS, header: s.cols.namespace },
        { key: "desired", header: s.cols.desired, width: "56px", align: "right" },
        { key: "ready", header: s.cols.ready, width: "64px", align: "right" },
        { key: "image", header: s.cols.image, width: "minmax(170px,1.6fr)" },
        { key: "status", header: "", width: "minmax(80px,auto)", align: "right" },
      ]}
      toRow={(d) => ({
        key: `${d.namespace}/${d.name}`,
        ref: { namespace: d.namespace, name: d.name },
        name: d.name,
        service: true,
        tone: toneOf(d.status.tone),
        cells: { namespace: mut(d.namespace), desired: <span className="num">{d.desired}</span>, ready: <span className="num">{d.readyText}</span>, image: <span className="mono clip" title={d.image || undefined}>{d.imageText || "—"}</span>, status: <Tag tone={d.status.code === "ready" ? "" : toneOf(d.status.tone)}>{s.workload[d.status.code] ?? d.status.code}</Tag> },
      })}
    />
  );
}

const JOB_TONE: Record<string, "" | "warn" | "crit" | "ok"> = { failed: "crit", running: "", succeeded: "ok", pending: "" };

export function JobList({ clusterId, filter }: Props) {
  const { s, since, duration } = useText();
  const query = useQuery(jobListQuery(clusterId));
  return (
    <KindTable<JobItem>
      kind="job"
      title={s.kinds.job}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { ...NS, header: s.cols.namespace },
        { key: "status", header: s.cols.status, width: "80px" },
        { key: "completed", header: s.cols.completed, width: "56px", align: "right" },
        { key: "started", header: s.cols.started, width: "88px", align: "right" },
        { key: "duration", header: s.cols.duration, width: "72px", align: "right" },
      ]}
      toRow={(j) => ({
        key: `${j.namespace}/${j.name}`,
        ref: { namespace: j.namespace, name: j.name },
        name: j.name,
        tone: JOB_TONE[j.result.code] === "crit" ? "crit" : "",
        cells: { namespace: mut(j.namespace), status: <Tag tone={JOB_TONE[j.result.code] === "crit" ? "crit" : ""}>{s.job[j.result.code] ?? j.result.code}</Tag>, completed: <span className="num">{j.succeeded}</span>, started: since(j.startTime), duration: duration(j.durationSeconds) },
      })}
    />
  );
}

export function CronJobList({ clusterId, filter }: Props) {
  const { s, since, duration, at } = useText();
  const query = useQuery(cronJobListQuery(clusterId));
  return (
    <KindTable<CronJobItem>
      kind="cronjob"
      title={s.kinds.cronjob}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { ...NS, header: s.cols.namespace },
        { key: "schedule", header: s.cols.nextRun, width: "minmax(110px,1fr)" },
        { key: "lastRun", header: s.cols.lastRun, width: "88px", align: "right" },
        { key: "lastResult", header: s.cols.lastResult, width: "minmax(110px,auto)" },
        { key: "suspended", header: s.cols.suspended, width: "72px", align: "right" },
      ]}
      toRow={(c) => {
        const failed = c.lastRun?.result.code === "failed";
        return {
          key: `${c.namespace}/${c.name}`,
          ref: { namespace: c.namespace, name: c.name },
          name: c.name,
          tone: failed ? "crit" : "",
          cells: {
            namespace: mut(c.namespace),
            // 下一次由后端按 cron 与时区算好；暂停了或读不懂时显示原文
            schedule: c.nextRunAt ? <span className="num" title={c.schedule}>{at(c.nextRunAt)}</span> : mono(c.schedule),
            lastRun: c.lastRun ? since(c.lastRun.at) : s.none,
            lastResult: c.lastRun ? <span>{s.job[c.lastRun.result.code] ?? c.lastRun.result.code} · {duration(c.lastRun.durationSeconds)}</span> : s.none,
            suspended: c.suspend ? <Tag tone="warn">{s.suspended}</Tag> : s.notSuspended,
          },
        };
      }}
    />
  );
}
