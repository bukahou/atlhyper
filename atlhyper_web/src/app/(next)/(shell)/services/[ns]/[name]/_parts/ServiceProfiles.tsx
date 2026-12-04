"use client";

/**
 * 服务详情「剖析」页签（S3）：一句结论 +「抓一次剖析」、火焰图（底色分自己的代码 / 库 / 停住的地方）、
 * 占得最多的、抓过的（点一条看那一次）。能抓哪些 Pod、结论与「占得最多的」都由后端给，这里只画。
 * 结果要 profiles.read（里面是函数名与代码结构），抓要 cluster.operate；现在抓不了时写明原因与怎么打开，抓过的照样列出。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { toast } from "sonner";
import type {
  Profile,
  ProfileKind,
  ProfileSummary,
  ProfileTargets,
} from "@/api/profiles";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { formatBytes } from "@/lib/format";
import {
  captureProfileMutation,
  profileDetailQuery,
  profileListQuery,
  profileTargetsQuery,
} from "@/queries/profiles";
import { FlameChart } from "@/ui/charts/FlameChart";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { Btn, MeterValue, Skeleton } from "@/ui/primitives/basic";
import { AiLine, Card, CardBody, Field, Note } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { Locked, LockedAction } from "@/ui/states/Locked";
import { useLockText } from "@/ui/hooks/useLockText";
import { QueryBlock } from "@/ui/states/QueryBlock";

type Unit = Profile["total"]["unit"];

function useFormat() {
  const { t } = useI18n();
  const p = t.ui.profiles;
  return (v: number, unit: Unit): string => {
    switch (unit) {
      case "nanoseconds":
        return msText(v / 1e6, t.ui.services.units);
      case "bytes":
        return formatBytes(v, 1);
      case "goroutines":
        return fill(p.units.goroutines, { n: v });
    }
  };
}

function useNoteText() {
  const { t } = useI18n();
  const p = t.ui.profiles;
  return (x: ProfileSummary): string => {
    if (!x.note) return "";
    const params: Record<string, string | number> = {};
    for (const [k, v] of Object.entries(x.note.params))
      params[k] = typeof v === "number" ? v : String(v);
    return fill(p.notes[x.note.code] ?? x.note.code, params);
  };
}

export function ServiceProfiles({
  namespace,
  service,
}: {
  namespace: string;
  service: string;
}) {
  const { t } = useI18n();
  const p = t.ui.profiles;
  const can = useCan();
  const { clusterId } = useCurrentCluster();
  const svc = { clusterId, namespace, service };
  const canRead = can("profiles.read");
  const lockText = useLockText("profiles.read", "see");
  const targets = useQuery(profileTargetsQuery(svc));
  const list = useQuery(profileListQuery(svc, canRead));
  const [picked, setPicked] = useState<string | null>(null);
  const [capturing, setCapturing] = useState(false);
  const items = list.data?.items ?? [];
  const current = picked ?? items[0]?.id ?? null;
  const detail = useQuery(profileDetailQuery(current, canRead));
  const noteText = useNoteText();

  const tg = targets.data;
  if (!tg) {
    return (
      <Card className="c12">
        <QueryBlock query={targets} requireCluster>
          {() => null}
        </QueryBlock>
      </Card>
    );
  }
  if (!tg.instrumented) {
    // 现在抓不了（认不出 Pod、没有剖析端口、副本为 0），抓过的照样能看
    return (
      <>
        <NotInstrumented targets={tg} />
        {canRead && items.length > 0 && (
          <>
            <ProfileView detail={detail.data} pending={!!current && detail.isPending} failed={!!current && detail.isError} />
            <History items={items} current={current} onPick={setPicked} failed={list.isError} />
          </>
        )}
      </>
    );
  }
  return (
    <>
      <AiLine
        className="c12"
        action={
          can("cluster.operate") ? (
            <Btn small onClick={() => setCapturing(true)}>
              {p.capture}
            </Btn>
          ) : (
            <LockedAction need="cluster.operate">{p.capture}</LockedAction>
          )
        }
      >
        {!canRead ? (
          <span>{fill(p.lockedLine, { lock: lockText.title })}</span>
        ) : list.isError ? (
          <span>{t.ui.states.loadFailed}</span>
        ) : items.length > 0 ? (
          <b>{noteText(items.find((x) => x.id === current) ?? items[0])}</b>
        ) : list.isPending ? null : (
          <span>{p.noneYet}</span>
        )}
      </AiLine>
      {!canRead ? (
        <Card className="c12">
          <CardBody>
            <Locked need="profiles.read" />
          </CardBody>
        </Card>
      ) : (
        <ProfileView
          detail={detail.data}
          pending={!!current && detail.isPending}
          failed={!!current && detail.isError}
        />
      )}
      {canRead && (
        <History items={items} current={current} onPick={setPicked} failed={list.isError} />
      )}
      {capturing && (
        <CaptureModal
          targets={tg}
          namespace={namespace}
          service={service}
          onClose={() => setCapturing(false)}
          onDone={(id) => setPicked(id)}
        />
      )}
    </>
  );
}

function NotInstrumented({ targets }: { targets: ProfileTargets }) {
  const { t } = useI18n();
  const p = t.ui.profiles;
  return (
    <Card title={p.notInstrumented} className="c12">
      <CardBody>
        <Note>{p.reasons[targets.reason] ?? targets.reason}</Note>
        <p className="sm mut">{fill(p.howTo, { port: targets.portName })}</p>
      </CardBody>
    </Card>
  );
}

function ProfileView({
  detail,
  pending,
  failed,
}: {
  detail: Profile | undefined;
  pending: boolean;
  failed: boolean;
}) {
  const { t } = useI18n();
  const p = t.ui.profiles;
  const format = useFormat();
  const now = useNow(60_000);
  if (pending) {
    return (
      <Card className="c12">
        <CardBody>
          <Skeleton width="60%" />
        </CardBody>
      </Card>
    );
  }
  if (!detail) {
    if (!failed) return null;
    return (
      <Card className="c12">
        <CardBody>
          <div className="empty">{t.ui.states.loadFailed}</div>
        </CardBody>
      </Card>
    );
  }
  const kind = detail.kind;
  const who =
    detail.requestedBy.kind === "plan"
      ? fill(p.byPlan, { id: detail.requestedBy.planId })
      : detail.requestedBy.name;
  const when = [
    shortDateTime(detail.capturedAt, now),
    detail.seconds > 0 ? fill(p.capturedFor, { s: detail.seconds }) : "",
  ]
    .filter(Boolean)
    .join(" · ");
  const blocked = kind === "goroutine";
  return (
    <>
      <Card
        title={p.flameTitle[kind]}
        aside={
          <span>
            {fill(p.capturedBy, { time: when, pod: detail.pod, who })}
          </span>
        }
        className="c12"
      >
        <FlameChart
          tree={detail.tree}
          label={p.flameTitle[kind]}
          format={(v) => format(v, detail.total.unit)}
          otherLabel={p.other}
          shareLabel={p.share}
        />
        <div className="chain-ft">
          <div className="legend">
            <span>
              <i className="own" />
              {p.legend.own}
            </span>
            <span>
              <i className="lib" />
              {p.legend.lib}
            </span>
            {blocked && (
              <span>
                <i className="hotf" />
                {p.legend.blocked}
              </span>
            )}
          </div>
          <span className="end">{p.legend.hint}</span>
        </div>
      </Card>
      <Card
        title={p.topTitle[kind]}
        aside={<span>{format(detail.total.value, detail.total.unit)}</span>}
        className="c7"
      >
        <Table
          label={p.topTitle[kind]}
          columns={[
            {
              key: "what",
              header: blocked ? p.topCols.whatBlocked : p.topCols.what,
              width: "minmax(200px,2fr)",
              wrap: true,
            },
            {
              key: "value",
              header: p.topCols.value,
              width: "minmax(150px,1fr)",
            },
          ]}
          rows={detail.top.map((x, i) => {
            const pct =
              detail.total.value > 0 ? (x.value / detail.total.value) * 100 : 0;
            return {
              key: `${i}-${x.label.raw}`,
              cells: {
                what: x.label.code ? (
                  (p.labels[x.label.code] ?? x.label.raw)
                ) : (
                  <span className="mono">{x.label.raw}</span>
                ),
                value: (
                  <MeterValue
                    value={pct}
                    tone={x.class === "blocked" ? "crit" : ""}
                  >
                    {`${format(x.value, detail.total.unit)} · ${pct.toFixed(1)}%`}
                  </MeterValue>
                ),
              },
            };
          })}
        />
      </Card>
    </>
  );
}

function History({
  items,
  current,
  onPick,
  failed,
}: {
  items: ProfileSummary[];
  current: string | null;
  onPick: (id: string) => void;
  failed: boolean;
}) {
  const { t } = useI18n();
  const p = t.ui.profiles;
  const now = useNow(60_000);
  return (
    <Card
      title={p.history}
      aside={<span>{p.historyAside}</span>}
      className="c5"
    >
      {items.length === 0 ? (
        <div className="empty">{failed ? t.ui.states.loadFailed : p.noneYet}</div>
      ) : (
        items.map((x) => (
          <button
            key={x.id}
            type="button"
            className={`inc${x.id === current ? "" : " done"}`}
            onClick={() => onPick(x.id)}
            aria-pressed={x.id === current}
          >
            <i className={`dot${x.id === current ? " acc" : ""}`} />
            <b>
              {[
                shortDateTime(x.capturedAt, now),
                p.kindShort[x.kind] ?? x.kind,
                x.pod,
              ].join(" · ")}
            </b>
            <span>
              {x.requestedBy.kind === "plan"
                ? fill(p.byPlan, { id: x.requestedBy.planId })
                : x.requestedBy.name}
            </span>
          </button>
        ))
      )}
    </Card>
  );
}

function CaptureModal({
  targets,
  namespace,
  service,
  onClose,
  onDone,
}: {
  targets: ProfileTargets;
  namespace: string;
  service: string;
  onClose: () => void;
  onDone: (id: string) => void;
}) {
  const { t } = useI18n();
  const p = t.ui.profiles;
  const m = p.modal;
  const { clusterId } = useCurrentCluster();
  const capture = useMutation(captureProfileMutation());
  const [pod, setPod] = useState(targets.pods[0]?.name ?? "");
  const [kind, setKind] = useState<ProfileKind>(targets.kinds[0] ?? "cpu");
  const [seconds, setSeconds] = useState(targets.cpuSeconds[0] ?? 10);
  const submit = () =>
    capture.mutate(
      {
        clusterId,
        namespace,
        service,
        pod,
        kind,
        seconds: kind === "cpu" ? seconds : 0,
      },
      {
        onSuccess: (res) => {
          toast(m.done);
          onDone(res.id);
          onClose();
        },
        onError: (err) => {
          const code = isAxiosError(err)
            ? ((err.response?.data as { code?: string } | undefined)?.code ??
              "")
            : "";
          toast.error(
            fill(m.failed, { reason: m.reasonsFailed[code] ?? code }),
          );
        },
      },
    );
  return (
    <Modal
      title={m.title}
      onClose={onClose}
      footer={
        <ModalActions
          onCancel={onClose}
          onConfirm={submit}
          confirm={capture.isPending ? m.running : m.submit}
          pending={capture.isPending}
          disabled={!pod}
        />
      }
    >
      <Field label={m.pod}>
        <select
          className="input"
          value={pod}
          onChange={(e) => setPod(e.target.value)}
        >
          {targets.pods.map((x) => (
            <option key={x.name} value={x.name}>
              {x.name}
            </option>
          ))}
        </select>
      </Field>
      <Field label={m.kind}>
        <select
          className="input"
          value={kind}
          onChange={(e) => setKind(e.target.value as ProfileKind)}
        >
          {targets.kinds.map((k) => (
            <option key={k} value={k}>
              {p.kinds[k] ?? k}
            </option>
          ))}
        </select>
      </Field>
      {kind === "cpu" && (
        <Field label={m.seconds}>
          <select
            className="input"
            value={seconds}
            onChange={(e) => setSeconds(Number(e.target.value))}
          >
            {targets.cpuSeconds.map((s) => (
              <option key={s} value={s}>
                {fill(m.secondsN, { n: s })}
              </option>
            ))}
          </select>
        </Field>
      )}
      <p className="sm mut">{m.what}</p>
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
