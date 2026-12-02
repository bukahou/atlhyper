"use client";

/**
 * 编辑「能自己动手的操作」：每条 = 改动 + 对象类型（目前只有 Deployment）+ 命名空间（空 = 所有）。
 * 保存时连同档位一起提交（从「自己动手」那一档点进来时保存后切到 3 档）。合不合格由后端判。
 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { toast } from "sonner";
import type { AIAutonomy, AutonomyRule } from "@/api/ai-autonomy";
import { useI18n } from "@/i18n/context";
import { updateAIAutonomyMutation } from "@/queries/ai-settings";
import { Btn } from "@/ui/primitives/basic";
import { ListInput } from "@/ui/primitives/ListInput";
import { Modal, ModalActions } from "@/ui/overlays/Modal";

export function AllowlistModal({ autonomy, level, onClose }: { autonomy: AIAutonomy; level: number; onClose: () => void }) {
  const { t } = useI18n();
  const m = t.ui.ai.allowlistModal;
  const s = t.ui.ai.autonomy;
  const [rules, setRules] = useState<AutonomyRule[]>(autonomy.allowlist);
  const save = useMutation(updateAIAutonomyMutation());
  const set = (i: number, r: AutonomyRule) => setRules(rules.map((x, j) => (j === i ? r : x)));

  const submit = () =>
    save.mutate(
      { level, allowlist: rules },
      {
        onSuccess: () => {
          toast(s.savedToast);
          onClose();
        },
        onError: (e) => toast.error(isAxiosError(e) && e.response?.status === 400 ? s.invalid : s.failed),
      },
    );

  return (
    <Modal wide title={m.title} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={level === 3 && autonomy.level !== 3 ? m.saveAndUse : t.ui.common.save} pending={save.isPending} />}>
      <p className="sm mut">{m.hint}</p>
      <div className="rules">
        {rules.length === 0 && <p className="sm mut">{m.empty}</p>}
        {rules.map((r, i) => (
          <div className="rule" key={i}>
            <label className="field">
              <span>{m.change}</span>
              <select className="input" value={r.change} onChange={(e) => set(i, { ...r, change: e.target.value as AutonomyRule["change"] })}>
                {/* 可选项来自后端；已存的、不再允许的那一项也留在下拉里，标出来让人去掉 */}
                {(autonomy.allowedChanges.includes(r.change) ? autonomy.allowedChanges : [...autonomy.allowedChanges, r.change]).map((c) => (
                  <option key={c} value={c}>
                    {m.changes[c]}
                    {autonomy.allowedChanges.includes(c) ? "" : m.disallowed}
                  </option>
                ))}
              </select>
            </label>
            <ListInput label={m.namespaces} values={r.namespaces} onChange={(namespaces) => set(i, { ...r, namespaces })} placeholder={m.namespacesPlaceholder} invalidText="" duplicateText={m.duplicate} />
            <Btn small onClick={() => setRules(rules.filter((_, j) => j !== i))}>{m.remove}</Btn>
          </div>
        ))}
      </div>
      <div>
        <Btn small icon="plus" onClick={() => setRules([...rules, { change: "restart", targetKinds: ["Deployment"], namespaces: [] }])}>{m.add}</Btn>
      </div>
    </Modal>
  );
}
