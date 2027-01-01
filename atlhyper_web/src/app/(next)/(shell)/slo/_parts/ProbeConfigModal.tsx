"use client";

/**
 * 改一个入口的外部探测：打开哪个路径、什么算打得开、多久一次、连续失败几次算打不开。
 * 可选范围由后端随配置列表给；这里只做「是不是整数」的输入检查，其余由后端校验，不合格时按后端给的字段与原因代码写成话。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { ProbeConfigList, ProbeTargetView } from "@/api/probes";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { fieldProblemOf } from "@/lib/field-problem";
import { probeConfigQuery, setProbeConfigMutation } from "@/queries/probes";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Seg } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { QueryBlock } from "@/ui/states/QueryBlock";

const int = (raw: string): number | null => (/^\d+$/.test(raw.trim()) ? Number(raw.trim()) : null);

/** initialHost 打开时先选中哪个网址；它不在能改的里面（集群的路由里没有它）时照实说，不换成别的网址 */
export function ProbeConfigModal({ initialHost, onClose }: { initialHost: string; onClose: () => void }) {
  const { t } = useI18n();
  const m = t.ui.slo.probes.modal;
  const { clusterId } = useCurrentCluster();
  const config = useQuery(probeConfigQuery(clusterId, true));
  if (!config.data || config.data.items.length === 0) {
    // 取数中、出错或没有入口：同一个弹窗里显示状态
    return (
      <Modal title={m.title} onClose={onClose}>
        <QueryBlock query={config} requireCluster isEmpty={(d) => d.items.length === 0} empty={m.empty}>
          {() => null}
        </QueryBlock>
      </Modal>
    );
  }
  if (!config.data.items.some((it) => it.host === initialHost)) {
    return (
      <Modal title={m.title} onClose={onClose}>
        <Note>{fill(m.notListed, { host: initialHost })}</Note>
      </Modal>
    );
  }
  return <ConfigForm list={config.data} clusterId={clusterId} initialHost={initialHost} onClose={onClose} />;
}

function ConfigForm({ list, clusterId, initialHost, onClose }: { list: ProbeConfigList; clusterId: string; initialHost: string; onClose: () => void }) {
  const { t } = useI18n();
  const m = t.ui.slo.probes.modal;
  const now = useNow(60_000);
  const save = useMutation(setProbeConfigMutation());
  const [host, setHost] = useState(() => (list.items.find((it) => it.host === initialHost) ?? list.items[0])?.host ?? "");
  const current = list.items.find((it) => it.host === host) ?? list.items[0];
  const [draft, setDraft] = useState(() => fromView(current));
  const pick = (h: string) => {
    setHost(h);
    const next = list.items.find((it) => it.host === h);
    if (next) setDraft(fromView(next));
  };
  const interval = int(draft.interval);
  const failAfter = int(draft.failAfter);
  const o = list.options;
  const fieldLabel: Record<string, string> = { path: m.path, expect: m.expect, intervalSeconds: m.interval, failAfter: m.failAfter };
  const problem = fieldProblemOf(save.error);
  const failure = !save.error ? "" : problem && m.problems[problem.problem] ? fill(m.problems[problem.problem], { ...problem.params, field: fieldLabel[problem.field] ?? problem.field }) : m.failed;
  return (
    <Modal
      title={m.title}
      onClose={onClose}
      footer={
        <ModalActions
          onCancel={onClose}
          confirm={m.save}
          pending={save.isPending}
          disabled={!current || interval === null || failAfter === null || draft.path.trim() === ""}
          onConfirm={() =>
            save.mutate(
              {
                host,
                input: { clusterId, path: draft.path.trim(), expect: draft.expect, intervalSeconds: interval ?? 0, failAfter: failAfter ?? 0 },
              },
              {
                onSuccess: () => {
                  toast(m.saved);
                  onClose();
                },
              },
            )
          }
        />
      }
    >
      <Field label={m.host}>
        <select className="input" value={host} onChange={(e) => pick(e.target.value)} aria-label={m.host}>
          {list.items.map((it) => (
            <option key={it.host} value={it.host}>
              {it.host}
            </option>
          ))}
        </select>
      </Field>
      {current && <p className="xs mut2">{current.configured ? fill(m.updated, { by: current.updatedBy || "—", at: shortDateTime(current.updatedAt, now) }) : m.defaulted}</p>}
      <Field label={m.path} hint={m.pathHint}>
        <input className="input mono" value={draft.path} maxLength={256} onChange={(e) => setDraft({ ...draft, path: e.target.value })} aria-label={m.path} />
      </Field>
      <Field label={m.expect}>
        <Seg
          label={m.expect}
          value={draft.expect}
          onChange={(v) => setDraft({ ...draft, expect: v })}
          options={o.expects.map((e) => ({ value: e, label: m.expects[e] ?? e }))}
        />
      </Field>
      <Field label={m.interval} hint={fill(m.intervalHint, { min: o.intervalMin, max: o.intervalMax })}>
        <input className="input" type="number" min={o.intervalMin} max={o.intervalMax} step={1} inputMode="numeric" value={draft.interval} onChange={(e) => setDraft({ ...draft, interval: e.target.value })} aria-label={m.interval} />
      </Field>
      <Field label={m.failAfter} hint={fill(m.failAfterHint, { min: o.failAfterMin, max: o.failAfterMax })}>
        <input className="input" type="number" min={o.failAfterMin} max={o.failAfterMax} step={1} inputMode="numeric" value={draft.failAfter} onChange={(e) => setDraft({ ...draft, failAfter: e.target.value })} aria-label={m.failAfter} />
      </Field>
      {failure && <Note tone="crit">{failure}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}

/** 表单初值取后端给的生效配置（没配置过的入口后端已填好默认值，这里不另写一份） */
function fromView(v: ProbeTargetView) {
  return {
    path: v.path,
    expect: v.expect,
    interval: String(v.intervalSeconds),
    failAfter: String(v.failAfter),
  };
}
