"use client";

/**
 * 编辑「能自己动手的操作」：每条 = 改动 + 对象类型（可选项随改动由后端给）+ 命名空间（空 = 所有）。
 * 保存时连同档位一起提交（从「自己动手」那一档点进来时保存后切到 3 档）。合不合格由后端判。
 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { AIAutonomy, AutonomyRule } from "@/api/ai-autonomy";
import { useI18n } from "@/i18n/context";
import { updateAIAutonomyMutation } from "@/queries/ai-settings";
import { Btn } from "@/ui/primitives/basic";
import { ListInput } from "@/ui/primitives/ListInput";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { autonomyFailureKey } from "@/lib/ai/autonomy-failure";
import { fill } from "@/lib/format/template";
import { inertNamespaces } from "@/lib/ai/protected-namespace";

export function AllowlistModal({ autonomy, level, onClose }: { autonomy: AIAutonomy; level: number; onClose: () => void }) {
  const { t } = useI18n();
  const m = t.ui.ai.allowlistModal;
  const s = t.ui.ai.autonomy;
  const [rules, setRules] = useState<AutonomyRule[]>(autonomy.allowlist);
  const save = useMutation(updateAIAutonomyMutation());
  const set = (i: number, r: AutonomyRule) => setRules(rules.map((x, j) => (j === i ? r : x)));
  /** 这种改动能选的对象类型（后端按执行方的名单给；DaemonSet 不能调副本数） */
  const kindsFor = (change: AutonomyRule["change"]) => autonomy.allowedTargets.find((x) => x.change === change)?.targetKinds ?? [];
  /** 换了改动：只留新改动也能做的对象类型，一个都不剩时取第一个 */
  const pickChange = (i: number, r: AutonomyRule, change: AutonomyRule["change"]) => {
    const allowed = kindsFor(change);
    const kept = r.targetKinds.filter((k) => allowed.includes(k));
    set(i, { ...r, change, targetKinds: kept.length > 0 ? kept : allowed.slice(0, 1) });
  };
  const toggleKind = (i: number, r: AutonomyRule, kind: AutonomyRule["targetKinds"][number], on: boolean) =>
    set(i, { ...r, targetKinds: on ? [...r.targetKinds, kind] : r.targetKinds.filter((k) => k !== kind) });

  const submit = () =>
    save.mutate(
      { level, allowlist: rules },
      {
        onSuccess: () => {
          toast(s.savedToast);
          onClose();
        },
        onError: (e) => toast.error(s[autonomyFailureKey(e)]),
      },
    );

  return (
    <Modal wide title={m.title} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={level === 3 && autonomy.level !== 3 ? m.saveAndUse : t.ui.common.save} pending={save.isPending} />}>
      <p className="sm mut">{m.hint}</p>
      <p className="sm mut">{fill(m.never, { list: autonomy.protectedNamespaces.join(t.ui.join.list) })}</p>
      <div className="rules">
        {rules.length === 0 && <p className="sm mut">{m.empty}</p>}
        {rules.map((r, i) => (
          <div className="rule" key={i}>
            <label className="field">
              <span>{m.change}</span>
              <select className="input" value={r.change} onChange={(e) => pickChange(i, r, e.target.value as AutonomyRule["change"])}>
                {/* 可选项来自后端；已存的、不再允许的那一项也留在下拉里，标出来让人去掉 */}
                {(autonomy.allowedChanges.includes(r.change) ? autonomy.allowedChanges : [...autonomy.allowedChanges, r.change]).map((c) => (
                  <option key={c} value={c}>
                    {m.changes[c]}
                    {autonomy.allowedChanges.includes(c) ? "" : m.disallowed}
                  </option>
                ))}
              </select>
            </label>
            <fieldset className="field">
              <legend>{m.targetKinds}</legend>
              <span className="row wrap">
                {kindsFor(r.change).map((k) => (
                  <label key={k} className="row">
                    <input type="checkbox" checked={r.targetKinds.includes(k)} onChange={(e) => toggleKind(i, r, k, e.target.checked)} />
                    <span className="mono">{k}</span>
                  </label>
                ))}
              </span>
            </fieldset>
            <div className="field">
              <span>{m.namespaces}</span>
              <ListInput label={m.namespaces} values={r.namespaces} onChange={(namespaces) => set(i, { ...r, namespaces })} placeholder={m.namespacesPlaceholder} invalidText="" duplicateText={m.duplicate} />
            </div>
            <InertNote namespaces={r.namespaces} autonomy={autonomy} />
            <Btn small onClick={() => setRules(rules.filter((_, j) => j !== i))}>{m.remove}</Btn>
          </div>
        ))}
      </div>
      <div>
        <Btn small icon="plus" onClick={() => setRules([...rules, { change: "restart", targetKinds: ["Deployment"], namespaces: [] }])}>{m.add}</Btn>
      </div>
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}

/** 这一条里写了、但不会生效的命名空间 */
function InertNote({ namespaces, autonomy }: { namespaces: string[]; autonomy: AIAutonomy }) {
  const { t } = useI18n();
  const inert = inertNamespaces(namespaces, autonomy.protectedNamespaces);
  if (inert.length === 0) return null;
  return <small className="field-error">{fill(t.ui.ai.allowlistModal.inert, { list: inert.join(t.ui.join.list) })}</small>;
}
