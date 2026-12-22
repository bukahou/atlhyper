"use client";

/** 页头的「新建维护时段」：填表要用后端给的上限，没取到之前点不了；条数到上限也点不了（为什么写在列表上方） */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { maintenanceWindowsQuery } from "@/queries/maintenance";
import { Btn } from "@/ui/primitives/basic";

export function AddWindowButton({ onAdd }: { onAdd: () => void }) {
  const { t } = useI18n();
  const list = useQuery(maintenanceWindowsQuery(true)).data;
  const full = list !== undefined && list.windows.length >= list.limits.maxWindows;
  return <Btn variant="primary" small icon="plus" onClick={onAdd} disabled={!list || full} title={full ? t.ui.maintenance.failures.conflict : undefined}>{t.ui.maintenance.add}</Btn>;
}
