"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { GitHubRepo } from "@/api/github";
import { useI18n } from "@/i18n/context";
import { setRepoServicesMutation } from "@/queries/github";
import { REPO_SERVICES_MAX, isServiceRefText, repoServicesProblem, serviceRefText, serviceRefsFromTexts } from "@/lib/repo-services-input";
import { fill } from "@/ui/format/template";
import { Note } from "@/ui/primitives/layout";
import { ListInput } from "@/ui/primitives/ListInput";
import { Modal, ModalActions } from "@/ui/overlays/Modal";

export function ServicesModal({ repo, onClose }: { repo: GitHubRepo; onClose: () => void }) {
  const { t } = useI18n();
  const g = t.ui.github;
  const [texts, setTexts] = useState(() => repo.services.map(serviceRefText));
  const save = useMutation(setRepoServicesMutation());
  const problem = repoServicesProblem(texts);
  const submit = () => {
    if (problem) return;
    save.mutate(
      { fullName: repo.fullName, services: serviceRefsFromTexts(texts) },
      {
        onSuccess: () => {
          toast(g.saved);
          onClose();
        },
        onError: () => toast(`${t.ui.common.failedPrefix}${t.githubPage.saveFailed}`),
      },
    );
  };
  return (
    <Modal title={fill(g.editTitle, { repo: repo.fullName })} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={t.ui.common.save} pending={save.isPending} disabled={!!problem} />}>
      <p className="sm mut">{fill(g.editHint, { max: REPO_SERVICES_MAX })}</p>
      <ListInput label={g.colServices} values={texts} onChange={setTexts} placeholder={g.editPlaceholder} validate={isServiceRefText} invalidText={g.invalid} duplicateText={g.duplicate} />
      {problem === "tooMany" && <Note tone="crit">{fill(g.tooMany, { max: REPO_SERVICES_MAX })}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
