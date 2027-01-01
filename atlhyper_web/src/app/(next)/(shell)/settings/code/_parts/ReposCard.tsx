"use client";

import type { GitHubRepo } from "@/api/github";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { Tag } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";

/** GitHub App 安装范围里的仓库（服务对应哪个仓库在「服务」页签） */
export function ReposCard({ repos }: { repos: GitHubRepo[] }) {
  const { t } = useI18n();
  const g = t.ui.github;
  return (
    <Card title={g.repos} aside={<span>{fill(g.reposAside, { n: repos.length })}</span>}>
      {repos.length === 0 ? (
        <div className="empty">{g.noRepos}</div>
      ) : (
        <Table
          label={g.repos}
          columns={[
            { key: "repo", header: g.colRepo, width: "minmax(220px,2fr)" },
            { key: "branch", header: g.colBranch, width: "minmax(120px,1fr)" },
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
              branch: <span className="mono mut2">{r.defaultBranch}</span>,
            },
          }))}
        />
      )}
    </Card>
  );
}
