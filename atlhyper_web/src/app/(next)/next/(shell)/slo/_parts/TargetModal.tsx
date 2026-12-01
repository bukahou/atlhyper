"use client";

/**
 * 改一个入口的 SLO 目标：可用性（%）、P95 延迟（毫秒）、滚动窗口（可选天数由后端给）。
 * 只做输入格式检查（是不是数），范围由后端校验，不合格时原样显示后端的说明。
 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { toast } from "sonner";
import type { DomainSLOV2 } from "@/types/slo";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { upsertSLOTargetMutation } from "@/queries/observe-slo";
import { fill } from "@/ui/format/template";
import { Seg } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";

const num = (raw: string): number | null => (/^\d+(\.\d+)?$/.test(raw.trim()) ? Number(raw.trim()) : null);

export function TargetModal({ domain, windowOptions, onClose }: { domain: DomainSLOV2; windowOptions: number[]; onClose: () => void }) {
  const { t } = useI18n();
  const s = t.ui.slo.target;
  const { clusterId } = useCurrentCluster();
  const save = useMutation(upsertSLOTargetMutation(clusterId));
  const [availability, setAvailability] = useState(String(domain.target.availability));
  const [p95, setP95] = useState(String(domain.target.p95Latency));
  const [windowDays, setWindowDays] = useState(String(domain.target.windowDays));
  const a = num(availability);
  const l = num(p95);
  const failure = save.error ? (isAxiosError(save.error) && typeof save.error.response?.data?.error === "string" ? save.error.response.data.error : s.failed) : "";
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
      <Field label={s.window}>
        <Seg label={s.window} value={windowDays} onChange={setWindowDays} options={windowOptions.map((d) => ({ value: String(d), label: fill(s.days, { n: d }) }))} />
      </Field>
      {failure && <Note tone="crit">{failure}</Note>}
    </Modal>
  );
}
