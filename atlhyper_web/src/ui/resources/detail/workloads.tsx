"use client";

/**
 * 抽屉里工作负载各类自己的块：Deployment、StatefulSet、DaemonSet、Job、CronJob。
 */
import type { CronJobDetail, DaemonSetDetail, DeploymentDetail, JobDetail, StatefulSetDetail } from "@/api/resource-detail";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Dot, Tag } from "@/ui/primitives/basic";
import { paths } from "@/lib/paths";
import { durationText } from "../change-text";
import { ContainerCard, Kv, mono, OwnerLine, PodRows, Section, type DetailTexts } from "./blocks";
import { Related } from "./Related";

type Strategy = DeploymentDetail["strategy"];

function strategyText(st: Strategy, d: DetailTexts): string {
  if (st.type === "rolling_update" && (st.maxUnavailable || st.maxSurge)) {
    return fill(d.rollingText, { unavailable: st.maxUnavailable || "—", surge: st.maxSurge || "—" }) + (st.partition ? fill(d.partitionText, { n: st.partition }) : "");
  }
  return (d.strategyType[st.type] ?? st.type) + (st.partition ? fill(d.partitionText, { n: st.partition }) : "");
}

function useTexts() {
  const { t } = useI18n();
  return { s: t.ui.resources, d: t.ui.resources.detail, j: t.ui.join, now: useNow(60_000) };
}

export function DeploymentBody({ x }: { x: DeploymentDetail }) {
  const { s, d, now } = useTexts();
  return (
    <>
      {x.services.length > 0 && (
        <div className="row wrap">
          {x.services.map((svc) => (
            <Btn key={svc.name} small href={paths.service(svc.namespace, svc.name)}>
              {d.viewService}
              {x.services.length > 1 && ` · ${svc.name}`}
            </Btn>
          ))}
        </div>
      )}
      <Section title={s.drawer.basics}>
        <Kv
          rows={[
            [d.replicas, fill(d.replicasText, { desired: x.replicas.desired, ready: x.replicas.ready })],
            [d.strategy, strategyText(x.strategy, d)],
            [d.selector, x.selector ? mono(x.selector) : null],
            [d.updatedAt, x.updatedAt ? shortDateTime(x.updatedAt, now) : null],
            [d.paused, x.paused ? <Tag tone="warn">{d.paused}</Tag> : null],
            [d.created, shortDateTime(x.createdAt, now)],
          ]}
        />
      </Section>
      <Section title={d.containers}>
        {x.containers.map((c) => (
          <ContainerCard key={c.name} c={c} />
        ))}
      </Section>
      <Section title={d.pods}>
        <PodRows pods={x.pods} collection={x.podsCollection} />
      </Section>
    </>
  );
}

export function StatefulSetBody({ x }: { x: StatefulSetDetail }) {
  const { s, d, now, j } = useTexts();
  return (
    <>
      <Section title={s.drawer.basics}>
        <Kv
          rows={[
            [d.replicas, fill(d.replicasText, { desired: x.replicas.desired, ready: x.replicas.ready })],
            [d.strategy, strategyText(x.strategy, d)],
            [d.serviceName, x.serviceName ? mono(x.serviceName) : null],
            [d.storage, x.volumeClaims.length > 0 ? x.volumeClaims.map((v) => fill(d.claimText, { name: v.name, size: v.storage || d.notSet, cls: v.storageClass || "—" })).join(j.clause) : null],
            [d.created, shortDateTime(x.createdAt, now)],
          ]}
        />
      </Section>
      <Section title={d.containers}>
        {x.containers.map((c) => (
          <ContainerCard key={c.name} c={c} />
        ))}
      </Section>
      <Section title={d.pods}>
        <PodRows pods={x.pods} collection={x.podsCollection} />
      </Section>
    </>
  );
}

export function DaemonSetBody({ x }: { x: DaemonSetDetail }) {
  const { s, d, now } = useTexts();
  const n = (v: number) => fill(d.countN, { n: v });
  return (
    <>
      <Section title={s.drawer.basics}>
        <Kv
          rows={[
            [d.desired, n(x.desired)],
            [d.ready, n(x.ready)],
            [d.unscheduled, <span key="unscheduled" className={x.unscheduled > 0 ? "hot" : undefined}>{n(x.unscheduled)}</span>],
            [d.misscheduled, x.misscheduled > 0 ? <span className="hot">{n(x.misscheduled)}</span> : null],
            [d.strategy, strategyText(x.strategy, d)],
            [d.created, shortDateTime(x.createdAt, now)],
          ]}
        />
      </Section>
      <Section title={d.containers}>
        {x.containers.map((c) => (
          <ContainerCard key={c.name} c={c} />
        ))}
      </Section>
      <Section title={d.pods}>
        <PodRows pods={x.pods} collection={x.podsCollection} />
      </Section>
    </>
  );
}

export function JobBody({ x }: { x: JobDetail }) {
  const { s, d, now, j } = useTexts();
  const running = x.result.code === "running";
  const slow = running && x.durationSeconds !== null && x.typicalSeconds !== null && x.durationSeconds > x.typicalSeconds * 2;
  return (
    <>
      {x.owner && <OwnerLine owner={x.owner} text={d.createdBy} />}
      <Section title={s.drawer.basics}>
        <Kv
          rows={[
            [d.started, x.startTime ? shortDateTime(x.startTime, now) : null],
            [d.finished, x.finishTime ? shortDateTime(x.finishTime, now) : null],
            [
              running ? d.elapsed : d.took,
              <span key="took">
                <b className={slow ? "hot" : undefined}>{durationText(x.durationSeconds, s)}</b>
                {x.typicalSeconds !== null && <span className="mut2">{j.comma}{fill(d.typical, { d: durationText(x.typicalSeconds, s) })}</span>}
              </span>,
            ],
            [d.completions, `${x.succeeded}${x.completions !== null ? ` / ${x.completions}` : ""}`],
            [s.job.failed, x.failed > 0 ? <span className="hot">{fill(d.failedTimes, { n: x.failed })}</span> : null],
            [d.backoffLimit, x.backoffLimit !== null ? fill(d.restartsN, { n: x.backoffLimit }) : null],
          ]}
        />
      </Section>
      <Section title={d.containers}>
        {x.containers.map((c) => (
          <ContainerCard key={c.name} c={c} />
        ))}
      </Section>
      <Section title={d.pods}>
        <PodRows pods={x.pods} collection={x.podsCollection} />
      </Section>
    </>
  );
}

const RUN_TONE = { running: "warn", failed: "crit", succeeded: "", pending: "" } as const;

export function CronJobBody({ x }: { x: CronJobDetail }) {
  const { s, d, now, j } = useTexts();
  return (
    <>
      <Section title={s.drawer.basics}>
        <Kv
          rows={[
            [d.schedule, mono(x.schedule)],
            [d.nextRun, x.nextRunAt ? shortDateTime(x.nextRunAt, now) : null],
            [d.suspendedText, x.suspend ? <Tag tone="warn">{d.suspendedText}</Tag> : null],
            [d.concurrency, d.concurrencyText[x.concurrencyPolicy] ?? x.concurrencyPolicy],
            [d.lastSchedule, x.lastScheduleTime ? shortDateTime(x.lastScheduleTime, now) : null],
            [d.lastSuccess, x.lastSuccessfulTime ? shortDateTime(x.lastSuccessfulTime, now) : null],
            [d.keep, fill(d.keepText, { ok: x.successfulKeep ?? "—", failed: x.failedKeep ?? "—" })],
          ]}
        />
      </Section>
      <Section title={d.runs}>
        <Related collection={x.runsCollection} empty={d.noRuns} isEmpty={x.runs.length === 0}>
          <div>
            {x.runs.map((r) => (
              <div key={r.job} className={`inc${r.result.code === "running" || r.result.code === "failed" ? "" : " done"}`}>
                <Dot tone={RUN_TONE[r.result.code]} />
                <b>
                  {r.startTime ? shortDateTime(r.startTime, now) : "—"} · {s.job[r.result.code] ?? r.result.code}{j.comma}{durationText(r.durationSeconds, s)}
                </b>
                <span className="mono">{r.job}</span>
              </div>
            ))}
            {x.typicalSeconds !== null && <p className="xs mut2">{fill(d.typical, { d: durationText(x.typicalSeconds, s) })}</p>}
          </div>
        </Related>
      </Section>
      <Section title={d.containers}>
        {x.containers.map((c) => (
          <ContainerCard key={c.name} c={c} />
        ))}
      </Section>
    </>
  );
}
