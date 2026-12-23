"use client";

/**
 * 设置 · 代码来源：「服务」页签按服务列代码来源（要 code.read；没有时整页演示数据 + 横幅），登记要 github.manage；
 * 「GitHub」页签是连接与安装范围里的仓库（要 github.manage）。带 ?ns=&svc=&env= 进来时打开登记对话框并预选这个服务。
 */
import { Suspense, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { ServiceCodeSource } from "@/api/code";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { codeSourcesQuery, unregisterCodeSourceMutation } from "@/queries/code";
import { MOCK_CODE_SOURCES } from "@/mock/code/data";
import { fill } from "@/ui/format/template";
import { AiLine, Tabs } from "@/ui/primitives/layout";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { SettingsFrame, useSettingsMode } from "@/ui/settings/SettingsFrame";
import { CODE_SETTINGS_TABS, paths, type CodeSettingsTab } from "@/ui/paths";
import { GitHubTab } from "./_parts/GitHubTab";
import { RegisterModal } from "./_parts/RegisterModal";
import { ServiceSourcesCard } from "./_parts/ServiceSourcesCard";

type Dialog = { kind: "register"; preset: ServiceCodeSource | null } | { kind: "remove"; target: ServiceCodeSource };

function CodeSettings() {
  const { t } = useI18n();
  const c = t.ui.codeSources;
  const router = useRouter();
  const params = useSearchParams();
  const raw = params.get("tab");
  const tab: CodeSettingsTab = CODE_SETTINGS_TABS.includes(raw as CodeSettingsTab) ? (raw as CodeSettingsTab) : "services";
  const mode = useSettingsMode("code");
  const real = mode === "real";
  const canManage = useCan()("github.manage");
  const { clusterId } = useCurrentCluster();
  const sources = useQuery(codeSourcesQuery(clusterId, real && tab === "services"));
  const remove = useMutation(unregisterCodeSourceMutation());
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const close = () => setDialog(null);

  // 从别处带着服务进来（错误详情「没有对应的仓库」、服务详情）：打开登记对话框并预选它
  const wanted = params.get("svc");
  const [handled, setHandled] = useState("");
  if (real && canManage && wanted && sources.data && handled !== wanted) {
    const ns = params.get("ns") ?? "";
    const env = params.get("env") ?? "";
    const hit = sources.data.data.find((r) => r.namespace === ns && r.service === wanted && r.environment === env) ?? null;
    setHandled(wanted);
    if (hit) setDialog({ kind: "register", preset: hit });
  }

  const services = (list: typeof MOCK_CODE_SOURCES) => (
    <>
      <AiLine>
        <b>{c.lead}</b>
        {t.ui.join.sentence}
        {c.leadBody}
      </AiLine>
      <ServiceSourcesCard list={list} canManage={real && canManage} onRegister={(r) => setDialog({ kind: "register", preset: r })} onRemove={(r) => setDialog({ kind: "remove", target: r })} />
      {dialog?.kind === "register" && <RegisterModal options={list.data} preset={dialog.preset} onClose={close} />}
    </>
  );

  return (
    <SettingsFrame section="code" mode={mode}>
      <Tabs value={tab} onChange={(next) => router.replace(paths.codeSettings(next), { scroll: false })} tabs={CODE_SETTINGS_TABS.map((value) => ({ value, label: c.tabs[value] }))} />
      {tab === "services" && (real ? <QueryBlock query={sources} requireCluster>{(list) => services(list)}</QueryBlock> : services(MOCK_CODE_SOURCES))}
      {tab === "github" && <GitHubTab demo={!real} canManage={real && canManage} />}
      {dialog?.kind === "remove" && dialog.target.registration && (
        <ConfirmModal
          danger
          title={fill(c.removeTitle, { service: `${dialog.target.namespace}/${dialog.target.service}` })}
          confirm={c.removeRegistration}
          pending={remove.isPending}
          onClose={close}
          onConfirm={() => {
            const r = dialog.target.registration!;
            remove.mutate(
              { namespace: r.namespace, service: r.service, environment: r.environment },
              { onSuccess: () => { toast(c.removed); close(); }, onError: () => toast(`${t.ui.common.failedPrefix}${t.githubPage.saveFailed}`) },
            );
          }}
        >
          <p className="sm mut">{c.removeBody}</p>
        </ConfirmModal>
      )}
    </SettingsFrame>
  );
}

export default function CodeSettingsPage() {
  return (
    <Suspense>
      <CodeSettings />
    </Suspense>
  );
}
