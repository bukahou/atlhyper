"use client";

/**
 * 设置 · AI：模型卡片、「用在哪、用了多少」。
 * 「AtlHyper 能做到哪一步」「限制」两张卡随动手的能力一起做（P4）。
 * 看：ai.settings.read；改：ai.settings.write。没有看的权限时整页演示数据 + 横幅。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { AIProvider, RoleBudget } from "@/api/ai-provider";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { aiBudgetsQuery, aiProvidersQuery, deleteAIProviderMutation } from "@/queries/ai-settings";
import { mockBudgets, mockProviderList } from "@/mock/ai-settings";
import { fill } from "@/ui/format/template";
import { Btn } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LockedAction } from "@/ui/states/Locked";
import { SettingsFrame, useSettingsMode } from "@/ui/settings/SettingsFrame";
import { ProviderCards } from "./_parts/ProviderCards";
import { ProviderModal } from "./_parts/ProviderModal";
import { UsageTable } from "./_parts/UsageTable";
import { BudgetModal } from "./_parts/BudgetModal";

type Dialog = { kind: "provider"; editing: AIProvider | null } | { kind: "deleteProvider"; target: AIProvider } | { kind: "budget"; budget: RoleBudget };

export default function AISettingsPage() {
  const { t } = useI18n();
  const a = t.ui.ai;
  const can = useCan();
  const mode = useSettingsMode("ai.settings.read");
  const real = mode === "real";
  const canWrite = real && can("ai.settings.write");
  const providers = useQuery(aiProvidersQuery(real));
  const budgets = useQuery(aiBudgetsQuery(real));
  const del = useMutation(deleteAIProviderMutation());
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const close = () => setDialog(null);

  const actions = canWrite ? (
    <Btn variant="primary" small icon="plus" onClick={() => setDialog({ kind: "provider", editing: null })}>{a.connect}</Btn>
  ) : (
    <LockedAction need="ai.settings.write">{a.connect}</LockedAction>
  );

  const body = (list: typeof mockProviderList, rows: RoleBudget[]) => (
    <>
      <Card title={a.models} aside={<span>{a.modelsAside}</span>}>
        <div className="card-bd">
          <ProviderCards providers={list.providers} models={list.models} canWrite={canWrite} onEdit={(p) => setDialog({ kind: "provider", editing: p })} onDelete={(p) => setDialog({ kind: "deleteProvider", target: p })} />
        </div>
      </Card>
      <UsageTable budgets={rows} canWrite={canWrite} onEdit={(b) => setDialog({ kind: "budget", budget: b })} />
      {dialog?.kind === "provider" && <ProviderModal editing={dialog.editing} models={list.models} onClose={close} />}
      {dialog?.kind === "budget" && <BudgetModal budget={dialog.budget} providers={list.providers} onClose={close} />}
    </>
  );

  return (
    <SettingsFrame section="ai" mode={mode} actions={actions}>
      {real ? (
        <QueryBlock query={providers}>{(list) => <QueryBlock query={budgets}>{(rows) => body(list, rows)}</QueryBlock>}</QueryBlock>
      ) : (
        body(mockProviderList, mockBudgets)
      )}
      {dialog?.kind === "deleteProvider" && (
        <ConfirmModal
          danger
          title={a.providerModal.deleteTitle}
          confirm={t.ui.common.delete}
          pending={del.isPending}
          onClose={close}
          onConfirm={() =>
            del.mutate(dialog.target.id, {
              onSuccess: () => {
                toast(a.providerModal.deletedToast);
                close();
              },
              onError: () => toast(`${t.ui.common.failedPrefix}${t.aiSettingsPage.deleteFailed}`),
            })
          }
        >
          <p className="sm mut">{fill(a.providerModal.deleteBody, { name: dialog.target.name })}</p>
        </ConfirmModal>
      )}
    </SettingsFrame>
  );
}
