"use client";

/**
 * 登记代码来源：从这个集群见过的服务里多选、填仓库（GitHub 连接里的仓库可直接选，公开仓库可手填）、子目录、环境（默认各环境都算）。
 * 合不合格、能不能读、与自动发现是否不同都由后端判（不合格时按 problem 与第几项说；照存的警告保存后列出）。
 */
import { useMemo, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { ServiceCodeSource } from "@/api/code";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { fieldProblemOf } from "@/lib/field-problem";
import { registrationItems, serviceKey, type RegistrationEnvMode } from "@/lib/code-sources";
import { registerCodeSourcesMutation } from "@/queries/code";
import { githubConnectionQuery, githubReposQuery } from "@/queries/github";
import { fill } from "@/lib/format/template";
import { Seg } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";

/** 一次最多登记几项（与后端 codelocate.MaxRegistrationItems 一致：超出时后端回 too_many，这里只用来提前提示） */
export const MAX_ITEMS = 50;

export function RegisterModal({ options, preset, onClose }: { options: ServiceCodeSource[]; preset: ServiceCodeSource | null; onClose: () => void }) {
  const { t } = useI18n();
  const c = t.ui.codeSources;
  const m = c.modal;
  const { clusterId } = useCurrentCluster();
  const reg = preset?.registration ?? null;
  const [picked, setPicked] = useState<Set<string>>(() => new Set(preset ? [serviceKey(preset)] : []));
  const [repo, setRepo] = useState(reg?.repo ?? "");
  const [subdir, setSubdir] = useState(reg?.subdir ?? "");
  const [envMode, setEnvMode] = useState<RegistrationEnvMode>(reg && reg.environment !== null ? "each" : "all");
  const [filter, setFilter] = useState("");
  const [problem, setProblem] = useState("");
  const connection = useQuery(githubConnectionQuery(true));
  const installed = useQuery(githubReposQuery(true, connection.data?.connected ?? false));
  const save = useMutation(registerCodeSourcesMutation());

  const choices = useMemo(() => {
    const q = filter.trim().toLowerCase();
    return options.filter((o) => o.seen && (!q || `${o.namespace}/${o.service}`.toLowerCase().includes(q)));
  }, [options, filter]);
  const selected = options.filter((o) => picked.has(serviceKey(o)));
  const items = registrationItems(selected, repo, subdir, envMode);
  const nameOf = (i: number) => (items[i] ? `${items[i].namespace}/${items[i].service}` : "");
  const toggle = (k: string) => setPicked((prev) => {
    const next = new Set(prev);
    if (next.has(k)) next.delete(k);
    else next.add(k);
    return next;
  });

  const submit = () => {
    setProblem("");
    save.mutate(
      { clusterId, items },
      {
        onSuccess: (res) => {
          if (res.warnings.length === 0) toast(m.saved);
          else toast(fill(m.savedWithWarnings, { n: res.warnings.length }) + res.warnings.map((w) => fill(c.warnings[w.code], { service: nameOf(w.index) })).join(t.ui.join.clause));
          onClose();
        },
        onError: (e) => {
          const p = fieldProblemOf(e);
          const index = typeof p?.params.index === "number" ? p.params.index : -1;
          setProblem(p && c.problems[p.problem] ? fill(c.problems[p.problem], { n: index + 1 }) : `${t.ui.common.failedPrefix}${t.githubPage.saveFailed}`);
        },
      },
    );
  };
  const blocked = items.length === 0 || repo.trim() === "" || items.length > MAX_ITEMS;

  return (
    <Modal wide title={preset && reg ? fill(m.editTitle, { service: `${preset.namespace}/${preset.service}` }) : m.title} onClose={onClose}
      footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={t.ui.common.save} pending={save.isPending} disabled={blocked} />}>
      <Field label={m.services} hint={m.servicesHint}>
        <input className="input" value={filter} onChange={(e) => setFilter(e.target.value)} placeholder={c.search} aria-label={c.search} />
        <div className="stack" role="group" aria-label={m.services} style={{ maxHeight: 220, overflowY: "auto", padding: 2 }}>
          {choices.map((o) => {
            const k = serviceKey(o);
            return (
              <label key={k} className="row">
                <input type="checkbox" checked={picked.has(k)} onChange={() => toggle(k)} />
                <span className="mono">{o.namespace}/{o.service}</span>
                <span className="xs mut2">{o.environment || c.noEnv}</span>
              </label>
            );
          })}
        </div>
        {selected.length === 0 && <small className="mut2">{m.pickService}</small>}
        {items.length > MAX_ITEMS && <small className="field-error">{fill(m.tooMany, { max: MAX_ITEMS })}</small>}
      </Field>
      <Field label={m.repo} hint={m.repoHint}>
        <input className="input mono" list="code-installed-repos" value={repo} onChange={(e) => setRepo(e.target.value)} placeholder={m.repoPlaceholder} aria-label={m.repo} />
        <datalist id="code-installed-repos" aria-label={m.installed}>
          {(installed.data ?? []).map((r) => <option key={r.fullName} value={r.fullName} />)}
        </datalist>
      </Field>
      <Field label={m.subdir}>
        <input className="input mono" value={subdir} onChange={(e) => setSubdir(e.target.value)} placeholder={m.subdirPlaceholder} aria-label={m.subdir} />
      </Field>
      <Field label={m.env}>
        <Seg label={m.env} value={envMode} onChange={setEnvMode} options={[{ value: "all", label: m.envAll }, { value: "each", label: m.envEach }]} />
      </Field>
      {problem && <Note tone="crit">{problem}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
