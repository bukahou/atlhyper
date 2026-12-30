"use client";

/** 收什么：指标与脚本一直收，系统日志选到哪一级，Docker 要不要，应用的链路要不要，另外的日志文件一行一条。加一台与改收什么共用 */
import type { MachineCollect } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import type { FieldProblem } from "@/lib/field-problem";
import { fill } from "@/ui/format/template";
import { Seg } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { APPS_TAKE, DOCKER_TAKES } from "./collect-text";

/** files 是输入框里的原样文字：改的时候不能一边打字一边把空行吃掉 */
export interface CollectDraft {
  logs: MachineCollect["logs"];
  docker: boolean;
  apps: boolean;
  files: string;
}

export const draftOf = (c: MachineCollect): CollectDraft => ({ ...c, files: c.files.join("\n") });

export function CollectFields({ value, onChange, problem }: { value: CollectDraft; onChange: (next: CollectDraft) => void; problem: FieldProblem | null }) {
  const { t } = useI18n();
  const s = t.ui.machines.collect;
  const wrong = problem?.field === "collect" ? s.problems[problem.problem] : undefined;
  return (
    <>
      <Field label={s.title} hint={s.alwaysHint}>
        <span className="sm">{s.always}</span>
      </Field>
      <Field label={s.logs} hint={s.logsHint}>
        <Seg label={s.logs} value={value.logs} options={(["warning", "all", "off"] as const).map((v) => ({ value: v, label: s.level[v] }))} onChange={(logs) => onChange({ ...value, logs })} />
      </Field>
      <label className="row sm">
        <input type="checkbox" checked={value.docker} onChange={(e) => onChange({ ...value, docker: e.target.checked })} />
        <span>
          {s.docker}
          <small className="mut2" style={{ display: "block" }}>{fill(s.dockerHint, DOCKER_TAKES)}</small>
        </span>
      </label>
      <label className="row sm">
        <input type="checkbox" checked={value.apps} onChange={(e) => onChange({ ...value, apps: e.target.checked })} />
        <span>
          {s.apps}
          <small className="mut2" style={{ display: "block" }}>{fill(s.appsHint, APPS_TAKE)}</small>
        </span>
      </label>
      <Field label={s.files} hint={s.filesHint}>
        <textarea className="input mono" rows={2} value={value.files} spellCheck={false} placeholder="/var/log/backup/*.log" onChange={(e) => onChange({ ...value, files: e.target.value })} />
      </Field>
      {wrong && <Note tone="crit">{fill(wrong, { path: String(problem?.params.path ?? "") })}</Note>}
    </>
  );
}
