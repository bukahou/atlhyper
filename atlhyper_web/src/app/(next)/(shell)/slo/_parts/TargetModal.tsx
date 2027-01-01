"use client";

/**
 * 改一个入口的 SLO 目标：可用性（%）、P95 延迟（毫秒）、滚动窗口（可选天数由后端给）。
 * 换成更长的窗口时，存着的数据还不满的写明先照多少天的判（后端给存了多久）。
 * 只做输入格式检查（是不是数），范围由后端校验：不合格时后端指出是哪一项（field），这里按语言文件说那一项的提示。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { toast } from "sonner";
import type { DomainSLOV2 } from "@/types/slo";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { sloDomainsForRangeQuery, upsertSLOTargetMutation } from "@/queries/observe-slo";
import { fill } from "@/lib/format/template";
import { useEnvGroup } from "@/ui/hooks/useEnvGroup";
import { Seg } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { dataSpanText } from "@/ui/slo/view-window";

const num = (raw: string): number | null => (/^\d+(\.\d+)?$/.test(raw.trim()) ? Number(raw.trim()) : null);

export function TargetModal({ domain, windowOptions, onClose }: { domain: DomainSLOV2; windowOptions: number[]; onClose: () => void }) {
  const { t } = useI18n();
  const s = t.ui.slo.target;
  const { clusterId } = useCurrentCluster();
  const save = useMutation(upsertSLOTargetMutation(clusterId));
  const [availability, setAvailability] = useState(String(domain.target.availability));
  const [p95, setP95] = useState(String(domain.target.p95Latency));
  const [windowDays, setWindowDays] = useState(String(domain.target.windowDays));
  const held = useHeldText(Number(windowDays), windowDays !== String(domain.target.windowDays));
  const a = num(availability);
  const l = num(p95);
  const badField = save.error && isAxiosError(save.error) ? (save.error.response?.data as { field?: unknown } | undefined)?.field : undefined;
  const failure = save.error ? ((typeof badField === "string" && s.invalid[badField]) || s.failed) : "";
  return (
    <Modal
      title={fill(s.title, { host: domain.domain })}
      onClose={onClose}
      footer={
        <ModalActions
          onCancel={onClose}
          confirm={s.save}
          pending={save.isPending}
          disabled={a === null || l === null}
          onConfirm={() =>
            save.mutate(
              { host: domain.domain, windowDays: Number(windowDays), availabilityTarget: a ?? 0, p95LatencyTarget: l ?? 0 },
              {
                onSuccess: () => {
                  toast(s.saved);
                  onClose();
                },
              },
            )
          }
        />
      }
    >
      <Field label={s.availability} hint={s.availabilityHint}>
        <input className="input" type="number" step="0.01" inputMode="decimal" value={availability} onChange={(e) => setAvailability(e.target.value)} aria-label={s.availability} />
      </Field>
      <Field label={s.p95} hint={s.p95Hint}>
        <input className="input" type="number" step="1" inputMode="numeric" value={p95} onChange={(e) => setP95(e.target.value)} aria-label={s.p95} />
      </Field>
      <Field label={s.window} hint={held}>
        <Seg label={s.window} value={windowDays} onChange={setWindowDays} options={windowOptions.map((d) => ({ value: String(d), label: fill(s.days, { n: d }) }))} />
      </Field>
      <Note>{s.what}</Note>
      {failure && <Note tone="crit">{failure}</Note>}
    </Modal>
  );
}

/** 选的那一个窗口存着的还不满时，先照多少天的数据判；满了、没有换窗口（asked 为假）时为空串 */
function useHeldText(days: number, asked: boolean): string {
  const { t } = useI18n();
  const s = t.ui.slo;
  const { clusterId } = useCurrentCluster();
  const query = sloDomainsForRangeQuery(clusterId, { since: `${days}d` }, useEnvGroup());
  const { data, isError } = useQuery({ ...query, enabled: asked && query.enabled });
  if (!asked) return "";
  if (isError) return s.target.heldUnread;
  if (!data || data.heldSeconds === null) return "";
  return data.heldSeconds === 0 ? s.target.heldNone : fill(s.target.held, { data: dataSpanText(data.heldSeconds, s, t.ui.incidents.chain.delay) });
}
