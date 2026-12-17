"use client";

import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { GitHubRepo } from "@/api/github";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { githubServiceOptionsQuery, setRepoServicesMutation } from "@/queries/github";
import { REPO_SERVICES_MAX, repoServicesProblem, rowsFromRefs, serviceRefsFromRows } from "@/lib/repo-services-input";
import { fill } from "@/ui/format/template";
import { Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { RepoServiceRows } from "./RepoServiceRows";

export function ServicesModal({ repo, onClose }: { repo: GitHubRepo; onClose: () => void }) {
  const { t } = useI18n();
  const g = t.ui.github;
  const { clusterId } = useCurrentCluster();
  // 已登记的环境原样带进来，保存时不丢
  const [rows, setRows] = useState(() => rowsFromRefs(repo.services));
  const options = useQuery(githubServiceOptionsQuery(clusterId, true));
  const save = useMutation(setRepoServicesMutation());
  const problem = repoServicesProblem(rows);
  const submit = () => {
    if (problem) return;
    save.mutate(
      { fullName: repo.fullName, services: serviceRefsFromRows(rows) },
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
      <RepoServiceRows rows={rows} onChange={setRows} options={options.data ?? []} />
      {problem === "tooMany" && <Note tone="crit">{fill(g.tooMany, { max: REPO_SERVICES_MAX })}</Note>}
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}
