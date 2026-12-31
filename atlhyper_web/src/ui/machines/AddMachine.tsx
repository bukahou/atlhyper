"use client";

/**
 * 「加一台机器」：先填名字、归在哪个集群、收什么、平时会不会关机，登记之后给命令。基础设施页与设置里都用它。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { fieldProblemOf } from "@/lib/field-problem";
import { addMachineMutation, machinesQuery } from "@/queries/machines";
import { clusterListQuery } from "@/queries/session";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { Field, Note } from "@/ui/primitives/layout";
import { CollectFields, draftOf } from "./CollectFields";
import { DEFAULT_COLLECT, filesOf } from "./collect-text";
import { InstallModal, type Issued } from "./InstallModal";

export function AddMachine({ clusterId: from, onClose }: { clusterId: string; onClose: () => void }) {
  const [issued, setIssued] = useState<Issued | null>(null);
  return issued ? <InstallModal issued={issued} onClose={onClose} /> : <NameModal from={from} onIssued={setIssued} onClose={onClose} />;
}

function NameModal({ from, onIssued, onClose }: { from: string; onIssued: (issued: Issued) => void; onClose: () => void }) {
  const { t } = useI18n();
  const s = t.ui.machines;
  const clusters = useQuery(clusterListQuery()).data ?? [];
  const [clusterId, setClusterId] = useState(from);
  const [name, setName] = useState("");
  const [sometimesOff, setSometimesOff] = useState(false);
  const [collect, setCollect] = useState(() => draftOf(DEFAULT_COLLECT));
  const intake = useQuery(machinesQuery(clusterId)).data?.intake ?? "ready";
  const add = useMutation(addMachineMutation());
  const problem = fieldProblemOf(add.error);
  const submit = () => add.mutate({ clusterId, name: name.trim(), sometimesOff, collect: { ...collect, files: filesOf(collect.files) }, deliver: (issued) => onIssued({ ...issued, clusterId }) });

  return (
    <Modal title={s.form.title} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={s.form.next} pending={add.isPending} disabled={name.trim() === "" || clusterId === ""} />}>
      <p className="sm mut">{s.form.systems}</p>
      <Field label={s.form.name} hint={s.form.nameHint}>
        <input
          className="input mono"
          value={name}
          placeholder="backup-01"
          autoCapitalize="none"
          spellCheck={false}
          onChange={(e) => {
            setName(e.target.value);
            add.reset();
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.nativeEvent.isComposing && name.trim() !== "" && !add.isPending) submit();
          }}
        />
      </Field>
      {add.isError && problem?.field !== "collect" && <Note tone="crit">{(problem && s.form.problems[problem.problem]) ?? s.form.failed}</Note>}
      {clusters.length > 1 && (
        <Field label={s.form.cluster}>
          <select className="input" value={clusterId} onChange={(e) => setClusterId(e.target.value)}>
            {clusters.map((c) => <option key={c.clusterId} value={c.clusterId}>{c.clusterId}</option>)}
          </select>
        </Field>
      )}
      <CollectFields
        value={collect}
        problem={problem}
        onChange={(next) => {
          setCollect(next);
          add.reset();
        }}
      />
      <label className="row sm">
        <input type="checkbox" checked={sometimesOff} onChange={(e) => setSometimesOff(e.target.checked)} />
        <span>
          {s.form.sometimesOff}
          <small className="mut2" style={{ display: "block" }}>{s.form.sometimesOffHint}</small>
        </span>
      </label>
      {intake !== "ready" && <Note tone="warn">{s.intake[intake]}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
