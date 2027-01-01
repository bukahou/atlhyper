"use client";

/**
 * 剖析页签的「抓一次剖析」：能抓的 Pod、种类、秒数都由后端给；带上页面选的环境（不带 = 后端按快照认）。
 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { toast } from "sonner";
import type { ProfileKind, ProfileTargets } from "@/api/profiles";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { captureProfileMutation } from "@/queries/profiles";
import { fill } from "@/lib/format/template";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { Field } from "@/ui/primitives/layout";

export function ProfileCaptureModal({
  targets,
  namespace,
  service,
  env,
  onClose,
  onDone,
}: {
  targets: ProfileTargets;
  namespace: string;
  service: string;
  env?: string;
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
        ...(env !== undefined ? { environment: env } : {}),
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
