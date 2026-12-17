"use client";

import type { GitHubRepo } from "@/api/github";
import { useI18n } from "@/i18n/context";
import { serviceRefText } from "@/lib/repo-services-input";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Tag } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { LockedAction } from "@/ui/states/Locked";

export function ReposCard({ repos, real, onEdit }: { repos: GitHubRepo[]; real: boolean; onEdit: (r: GitHubRepo) => void }) {
  const { t } = useI18n();
  const g = t.ui.github;
  const now = useNow(60_000);
  return (
    <Card title={g.repos} aside={<span>{fill(g.reposAside, { n: repos.length })}</span>}>
      {repos.length === 0 ? (
        <div className="empty">{g.noRepos}</div>
      ) : (
        <Table
          label={g.repos}
          columns={[
            { key: "repo", header: g.colRepo, width: "minmax(180px,1.3fr)" },
            { key: "services", header: g.colServices, width: "minmax(160px,1.3fr)", wrap: true },
            { key: "commit", header: g.colLastCommit, width: "minmax(200px,1.6fr)", wrap: true },
            { key: "ops", header: "", width: "minmax(120px,auto)", align: "right" },
          ]}
          rows={repos.map((r) => ({
            key: r.fullName,
            cells: {
              repo: (
                <span className="row">
                  <span className="mono">{r.fullName}</span>
                  {r.private && <Tag line>{g.private}</Tag>}
                </span>
              ),
              services:
                r.services.length > 0 ? (
                  <span className="mono">
                    {r.services
                      .map((x) => (x.environment === undefined ? serviceRefText(x) : fill(g.serviceWithEnv, { ref: serviceRefText(x), env: x.environment || t.ui.services.env.unlabeled })))
                      .join("、")}
                  </span>
                ) : (
                  <span className="mut2">{g.noServices}</span>
                ),
              commit:
                r.lastCommitStatus === "ok" && r.lastCommit ? (
                  <span className="mut2">{fill(g.commitLine, { time: shortDateTime(r.lastCommit.date, now), title: r.lastCommit.title, author: r.lastCommit.author })}</span>
                ) : (
                  <span className="mut2">{g.commitUnavailable}</span>
                ),
              ops: real ? <Btn small onClick={() => onEdit(r)}>{g.editServices}</Btn> : <LockedAction need="github.manage">{g.editServices}</LockedAction>,
            },
          }))}
        />
      )}
    </Card>
  );
}
