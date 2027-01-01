"use client";

/**
 * 设置 · AI：模型卡片、模型密钥、「用在哪、用了多少」、「AtlHyper 能做到哪一步」、「限制」、「AI 用什么语言写」。
 * 看：ai.settings.read；改：ai.settings.write。没有看的权限时整页演示数据 + 横幅。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { AIKey, AIProvider, RoleBudget } from "@/api/ai-provider";
import type { AIAutonomy } from "@/api/ai-autonomy";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { aiAutonomyQuery, aiBudgetsQuery, aiProvidersQuery, aiWritingLanguageQuery, deleteAIProviderMutation, updateAIAutonomyMutation, updateAIWritingLanguageMutation } from "@/queries/ai-settings";
import { demoDataIn } from "@/mock/demo-names";
import { mockAutonomy, mockBudgets, mockProviderList, mockWritingLanguage } from "@/mock/ai-settings";
import { fill } from "@/lib/format/template";
import { Btn } from "@/ui/primitives/basic";
import { Hint } from "@/ui/primitives/Hint";
import { Card } from "@/ui/primitives/layout";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LockedAction } from "@/ui/states/Locked";
import { SettingsFrame, useSettingsMode } from "@/ui/settings/SettingsFrame";
import { KeyCards } from "./_parts/KeyCards";
import { KeyDeleteModal } from "./_parts/KeyDeleteModal";
import { KeyModal } from "./_parts/KeyModal";
import { ProviderCards } from "./_parts/ProviderCards";
import { ProviderModal } from "./_parts/ProviderModal";
import { UsageTable } from "./_parts/UsageTable";
import { BudgetModal } from "./_parts/BudgetModal";
import { AutonomyCard, type Level } from "./_parts/AutonomyCard";
import { LimitsCard } from "./_parts/LimitsCard";
import { WritingLanguageCard } from "./_parts/WritingLanguageCard";
import type { AIWritingLanguage } from "@/api/ai-writing-language";
import { AllowlistModal } from "./_parts/AllowlistModal";
import { autonomyFailureKey } from "@/lib/ai/autonomy-failure";

type Dialog =
  | { kind: "provider"; editing: AIProvider | null }
  | { kind: "deleteProvider"; target: AIProvider }
  | { kind: "key"; editing: AIKey | null }
  | { kind: "deleteKey"; target: AIKey }
  | { kind: "budget"; budget: RoleBudget }
  | { kind: "level"; level: Level; autonomy: AIAutonomy }
  | { kind: "allowlist"; level: number; autonomy: AIAutonomy };

export default function AISettingsPage() {
  const { t, language } = useI18n();
  const a = t.ui.ai;
  const keyText = t.ui.credentials.keys;
  const can = useCan();
  const mode = useSettingsMode("ai");
  const real = mode === "real";
  const canWrite = real && can("ai.settings.write");
  const providers = useQuery(aiProvidersQuery(real));
  const budgets = useQuery(aiBudgetsQuery(real));
  const autonomy = useQuery(aiAutonomyQuery(real));
  const writing = useQuery(aiWritingLanguageQuery(real));
  const del = useMutation(deleteAIProviderMutation());
  const setLevel = useMutation(updateAIAutonomyMutation());
  const setWriting = useMutation(updateAIWritingLanguageMutation());
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const close = () => setDialog(null);

  const actions = canWrite ? (
    <Btn variant="primary" small icon="plus" onClick={() => setDialog({ kind: "provider", editing: null })}>{a.connect}</Btn>
  ) : (
    <LockedAction need="ai.settings.write">{a.connect}</LockedAction>
  );

  const pickLevel = (level: Level, current: AIAutonomy) =>
    setDialog(level === 3 ? { kind: "allowlist", level, autonomy: current } : { kind: "level", level, autonomy: current });

  const autonomyCard = (current: AIAutonomy) => (
    <AutonomyCard autonomy={current} canWrite={canWrite} onPick={(l) => pickLevel(l, current)} onEditAllowlist={() => setDialog({ kind: "allowlist", level: current.level, autonomy: current })} />
  );

  const writingCard = (current: AIWritingLanguage) => (
    <WritingLanguageCard
      setting={current}
      canWrite={canWrite}
      pending={setWriting.isPending}
      onPick={(language) =>
        setWriting.mutate(language, {
          onSuccess: () => toast(a.writing.savedToast),
          onError: () => toast.error(a.writing.failed),
        })
      }
    />
  );

  const usage = (rows: RoleBudget[]) => <UsageTable budgets={rows} canWrite={canWrite} onEdit={(b) => setDialog({ kind: "budget", budget: b })} />;
  const addKey = canWrite ? <Btn small icon="plus" onClick={() => setDialog({ kind: "key", editing: null })}>{keyText.add}</Btn> : <LockedAction need="ai.settings.write">{keyText.add}</LockedAction>;
  const modelCards = (list: typeof mockProviderList) => (
    <>
      <Card title={a.models} aside={<Hint>{a.modelsAside}</Hint>}>
        <div className="card-bd">
          <ProviderCards providers={list.providers} models={list.models} canWrite={canWrite} onEdit={(p) => setDialog({ kind: "provider", editing: p })} onDelete={(p) => setDialog({ kind: "deleteProvider", target: p })} />
        </div>
      </Card>
      <Card title={keyText.title} aside={<>{addKey}<Hint>{keyText.aside}</Hint></>}>
        <div className="card-bd">
          <KeyCards keys={list.keys} models={list.models} canWrite={canWrite} onEdit={(k) => setDialog({ kind: "key", editing: k })} onDelete={(k) => setDialog({ kind: "deleteKey", target: k })} />
        </div>
      </Card>
    </>
  );
  const limits = (current: AIAutonomy) => <LimitsCard autonomy={current} />;
  const body = (list: typeof mockProviderList) => (
    <>
      {/* 看得最多的在前：用了多少、能做到哪一步；一个模型都没有时，先接模型 */}
      {list.providers.length === 0 && modelCards(list)}
      {real ? <QueryBlock query={budgets}>{usage}</QueryBlock> : usage(demoDataIn(language, mockBudgets))}
      {real ? <QueryBlock query={autonomy}>{autonomyCard}</QueryBlock> : autonomyCard(mockAutonomy)}
      {list.providers.length > 0 && modelCards(list)}
      {real ? <QueryBlock query={writing}>{writingCard}</QueryBlock> : writingCard(mockWritingLanguage)}
      {real ? <QueryBlock query={autonomy}>{limits}</QueryBlock> : limits(mockAutonomy)}
      {dialog?.kind === "provider" && <ProviderModal editing={dialog.editing} list={list} onClose={close} />}
      {dialog?.kind === "key" && <KeyModal editing={dialog.editing} models={list.models} defaultProvider={list.defaultProvider} onClose={close} />}
      {dialog?.kind === "deleteKey" && <KeyDeleteModal target={dialog.target} onClose={close} />}
      {dialog?.kind === "budget" && <BudgetModal budget={dialog.budget} providers={list.providers} autonomy={real ? autonomy.data : mockAutonomy} onClose={close} />}
    </>
  );

  return (
    <SettingsFrame section="ai" mode={mode} actions={actions}>
      {real ? (
        <QueryBlock query={providers}>{body}</QueryBlock>
      ) : (
        body(demoDataIn(language, mockProviderList))
      )}
      {dialog?.kind === "allowlist" && <AllowlistModal autonomy={dialog.autonomy} level={dialog.level} onClose={close} />}
      {dialog?.kind === "level" && (
        <ConfirmModal
          title={fill(a.autonomy.confirmTitle, { name: a.autonomy.names[dialog.level] })}
          confirm={t.ui.common.save}
          pending={setLevel.isPending}
          onClose={close}
          onConfirm={() =>
            setLevel.mutate(
              { level: dialog.level, allowlist: dialog.autonomy.allowlist },
              {
                onSuccess: () => {
                  toast(a.autonomy.savedToast);
                  close();
                },
                onError: (e) => toast.error(a.autonomy[autonomyFailureKey(e)]),
              },
            )
          }
        >
          <p className="sm">{a.autonomy.confirms[dialog.level]}</p>
        </ConfirmModal>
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
