"use client";

/** 改一台收什么；存好之后说它自己会换上；早先那种装法的，给一条要在那台机器上再跑一次的命令（不带令牌：它用自己存着的） */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import type { Machine } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { fieldProblemOf } from "@/lib/field-problem";
import { machinesQuery, updateMachineMutation } from "@/queries/machines";
import { fill } from "@/lib/format/template";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { Btn } from "@/ui/primitives/basic";
import { Note } from "@/ui/primitives/layout";
import { CollectFields, draftOf } from "./CollectFields";
import { addsFiles, filesOf } from "./collect-text";
import { RerunCommand } from "./RerunCommand";

export function CollectModal({ machine: m, clusterId, onClose }: { machine: Machine; clusterId: string; onClose: () => void }) {
  const { t } = useI18n();
  const s = t.ui.machines.collect;
  const [draft, setDraft] = useState(() => draftOf(m.collect));
  const [before] = useState(m.collect.files); // 存好之后 m 就是新的了
  const publicUrl = useQuery(machinesQuery(clusterId)).data?.publicUrl;
  const save = useMutation(updateMachineMutation());
  const problem = fieldProblemOf(save.error);
  if (save.isSuccess) {
    const named = m.followsChanges && addsFiles(before, filesOf(draft.files));
    return (
      <Modal title={fill(s.savedTitle, { name: m.name })} onClose={onClose} footer={<Btn onClick={onClose}>{t.ui.common.close}</Btn>}>
        <p className="sm">{fill(named ? s.addedFiles : m.followsChanges ? s.switching : s.rerun, { name: m.name })}</p>
        {(named || !m.followsChanges) && <RerunCommand machine={m} publicUrl={publicUrl ?? ""} />}
      </Modal>
    );
  }
  return (
    <Modal
      title={fill(s.editTitle, { name: m.name })}
      onClose={onClose}
      footer={<ModalActions onCancel={onClose} onConfirm={() => save.mutate({ id: m.id, collect: { ...draft, files: filesOf(draft.files) } })} confirm={s.save} pending={save.isPending} />}
    >
      <CollectFields
        value={draft}
        problem={problem}
        lacks={m.lacks}
        onChange={(next) => {
          setDraft(next);
          save.reset();
        }}
      />
      {save.isError && !problem && <Note tone="crit">{t.ui.machines.failed}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
