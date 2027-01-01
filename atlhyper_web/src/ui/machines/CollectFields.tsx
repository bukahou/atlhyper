"use client";

/** 收什么：指标与脚本一直收，每个程序的用量读不读，系统日志选到哪一级，Docker 要不要，应用的链路要不要，另外的日志文件一行一条。加一台与改收什么共用 */
import type { MachineCollect, MachineLacks } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import type { FieldProblem } from "@/lib/field-problem";
import { fill } from "@/lib/format/template";
import { Seg, Tag } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { DOCKER_TAKES, lackNames } from "./collect-text";

/** files 是输入框里的原样文字：改的时候不能一边打字一边把空行吃掉 */
export interface CollectDraft {
  logs: MachineCollect["logs"];
  docker: boolean;
  apps: boolean;
  programs: boolean;
  files: string;
}

export const draftOf = (c: MachineCollect): CollectDraft => ({ ...c, files: c.files.join("\n") });

export function CollectFields({ value, onChange, problem, lacks }: { value: CollectDraft; onChange: (next: CollectDraft) => void; problem: FieldProblem | null; lacks?: MachineLacks }) {
  const { t } = useI18n();
  const s = t.ui.machines.collect;
  const wrong = problem?.field === "collect" ? s.problems[problem.problem] : undefined;
  // 还不知道是什么系统时，收不了的旁边注一句；知道是 Mac 就只留收得了的
  const noMac = lacks ? null : <Tag>{s.mac.tag}</Tag>;
  const files = (hint: string) => (
    <Field label={s.files} hint={hint}>
      <textarea className="input mono" rows={2} value={value.files} spellCheck={false} placeholder={lacks?.why === "mac" ? "/Users/Shared/backup/*.log" : "/var/log/backup/*.log"} onChange={(e) => onChange({ ...value, files: e.target.value })} />
    </Field>
  );
  const programs = (
    <label className="row sm">
      <input type="checkbox" checked={value.programs} onChange={(e) => onChange({ ...value, programs: e.target.checked })} />
      <span>
        {s.programs}
        <small className="mut2" style={{ display: "block" }}>{s.programsHint}</small>
      </span>
    </label>
  );
  const bad = wrong && <Note tone="crit">{fill(wrong, { path: String(problem?.params.path ?? "") })}</Note>;
  if (lacks?.why === "mac") {
    return (
      <>
        <Field label={s.title}><span className="sm">{s.mac.always}</span></Field>
        {programs}
        {files(s.mac.filesHint)}
        {bad}
        <p className="sm mut">{s.mac.collectTitle + t.ui.join.colon + fill(s.mac.collectLine, { what: lackNames(lacks.collect, t) })}</p>
      </>
    );
  }
  return (
    <>
      <Field label={s.title} hint={s.alwaysHint}>
        <span className="sm">{s.always}</span>
      </Field>
      {programs}
      <Field label={<>{s.logs} {noMac}</>} hint={s.logsHint}>
        <Seg label={s.logs} value={value.logs} options={(["warning", "all", "off"] as const).map((v) => ({ value: v, label: s.level[v] }))} onChange={(logs) => onChange({ ...value, logs })} />
      </Field>
      <label className="row sm">
        <input type="checkbox" checked={value.docker} onChange={(e) => onChange({ ...value, docker: e.target.checked })} />
        <span>
          {s.docker} {noMac}
          <small className="mut2" style={{ display: "block" }}>{fill(s.dockerHint, DOCKER_TAKES)}</small>
        </span>
      </label>
      <label className="row sm">
        <input type="checkbox" checked={value.apps} onChange={(e) => onChange({ ...value, apps: e.target.checked })} />
        <span>
          {s.apps} {noMac}
          <small className="mut2" style={{ display: "block" }}>{s.appsHint}</small>
        </span>
      </label>
      {files(lacks ? s.filesHint : `${s.filesHint} ${s.mac.filesHint}`)}
      {bad}
    </>
  );
}
