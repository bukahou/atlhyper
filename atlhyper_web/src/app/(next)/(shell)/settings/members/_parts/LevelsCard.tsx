"use client";

/** 四个等级：每一级在下一级基础上多了哪些权限（权限表由后端下发，名称用旧界面同一份文案） */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { permissionTableQuery } from "@/queries/admin";
import { FoldCard } from "@/ui/primitives/FoldCard";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";

export function LevelsCard() {
  const { t } = useI18n();
  const m = t.ui.members;
  const r = t.roles;
  const names = t.ui.levels.names as Record<number, string>;
  const table = useQuery(permissionTableQuery());
  const describe: Record<number, string> = { 0: r.memberDescription, 1: r.viewerDescription, 2: r.operatorDescription, 3: r.adminDescription };
  const label = (perm: string) => (r.permissionLabels as Record<string, string>)[perm] ?? perm;
  return (
    <FoldCard title={m.levels} summary={m.levelsAside}>
      <QueryBlock query={table}>
        {(pt) => (
          <Table
            label={m.levels}
            stack
            columns={[
              { key: "level", header: m.colLevel, width: "130px" },
              { key: "desc", header: "", width: "minmax(200px,1.4fr)", wrap: true },
              { key: "gains", header: m.colGains, width: "minmax(240px,2fr)", wrap: true },
            ]}
            rows={pt.levels.map((level) => ({
              key: String(level),
              cells: {
                level: <b className="w5">{`${level} · ${level === 0 ? m.guestAndMember : names[level]}`}</b>,
                desc: <span className="mut">{describe[level]}</span>,
                gains: pt.rows.filter((row) => row.minLevel === level).map((row) => label(row.permission)).join(t.ui.join.list),
              },
            }))}
          />
        )}
      </QueryBlock>
    </FoldCard>
  );
}
