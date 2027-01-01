"use client";

/**
 * 设置 · 通知：先是现在什么事会通知、发到哪里，再是改：接收人、规则、告警条件、静默、维护时段、发送记录、策略。
 * 页签写在地址里（?tab=），可分享、可后退；从事件点过来看一条维护时段的带 &window=编号。没有 notify.manage 时整页演示数据 + 横幅。
 */
import { Suspense, useEffect, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { deleteNotifyReceiverMutation, deleteNotifyRuleMutation } from "@/queries/notify-routing";
import { expireNotifySilenceMutation } from "@/queries/notify";
import { deleteConditionMutation } from "@/queries/conditions";
import type { AlertCondition } from "@/api/conditions";
import { notifyFailureText } from "@/lib/notify/notify-failure";
import { resumeStore } from "@/lib/login/reauth-resume";
import { useAuthStore } from "@/store/authStore";
import type { MaintenanceWindow } from "@/api/maintenance";
import type { NotifyReceiver, NotifyRule, NotifySilence, NotifySMTP } from "@/types/notify";
import { useReauth } from "@/ui/account/useReauth";
import { fill } from "@/lib/format/template";
import { Btn } from "@/ui/primitives/basic";
import { Tabs } from "@/ui/primitives/layout";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { LockedAction } from "@/ui/states/Locked";
import { SettingsFrame, useSettingsMode } from "@/ui/settings/SettingsFrame";
import { NOTIFY_TABS, paths, type NotifyTab } from "@/lib/paths";
import { OutlineTab } from "./_parts/OutlineTab";
import { ReceiversTab } from "./_parts/ReceiversTab";
import { ReceiverModal } from "./_parts/ReceiverModal";
import { SmtpModal, type SmtpDraft } from "./_parts/SmtpModal";
import { RulesTab } from "./_parts/RulesTab";
import { RuleModal } from "./_parts/RuleModal";
import { RuleTestModal } from "./_parts/RuleTestModal";
import { SilencesTab } from "./_parts/SilencesTab";
import { SilenceModal } from "./_parts/SilenceModal";
import { QuietChoice } from "./_parts/QuietChoice";
import { MaintenanceTab } from "./_parts/maintenance/MaintenanceTab";
import { AddWindowButton } from "./_parts/maintenance/AddWindowButton";
import { WindowModal, type WindowSeed } from "./_parts/maintenance/WindowModal";
import { WindowConfirm } from "./_parts/maintenance/WindowConfirm";
import { DeliveriesTab } from "./_parts/DeliveriesTab";
import { PolicyTab } from "./_parts/PolicyTab";
import { ConditionsTab } from "./_parts/ConditionsTab";
import { ConditionModal } from "./_parts/ConditionModal";

type Dialog =
  | { kind: "receiver"; editing: NotifyReceiver | null }
  | { kind: "deleteReceiver"; target: NotifyReceiver }
  | { kind: "smtp"; saved: NotifySMTP; draft?: SmtpDraft }
  | { kind: "rule"; editing: NotifyRule | null }
  | { kind: "deleteRule"; target: NotifyRule }
  | { kind: "ruleTest" }
  | { kind: "silence" }
  | { kind: "expireSilence"; target: NotifySilence }
  | { kind: "window"; seed: WindowSeed }
  | { kind: "confirmWindow"; action: "disable" | "enable" | "delete"; target: MaintenanceWindow }
  | { kind: "condition"; editing: AlertCondition | null }
  | { kind: "deleteCondition"; target: AlertCondition };

/** 离开去确认身份之前正在改发件设置：回来接着填 */
function resumedSmtp(doing: unknown): Extract<Dialog, { kind: "smtp" }> | null {
  return (doing as { kind?: unknown } | null)?.kind === "smtp" ? (doing as Extract<Dialog, { kind: "smtp" }>) : null;
}

function NotifySettings() {
  const { t } = useI18n();
  const n = t.notifications;
  const u = t.ui.notify;
  const router = useRouter();
  const params = useSearchParams();
  const raw = params.get("tab");
  const tab: NotifyTab = NOTIFY_TABS.includes(raw as NotifyTab) ? (raw as NotifyTab) : "now";
  const mode = useSettingsMode("notify");
  const [resumed] = useState(() => resumedSmtp(resumeStore.take(useAuthStore.getState().user?.id ?? 0, paths.notify("recv"))));
  const [dialog, setDialog] = useState<Dialog | null>(resumed);
  const resumedText = t.ui.account.reauth.resumed;
  useEffect(() => {
    if (resumed) toast(resumedText, { id: "reauth-resumed" });
  }, [resumed, resumedText]);
  const reauth = useReauth(paths.notify("recv"));
  const close = () => setDialog(null);
  const failure = (e: unknown) => toast(`${t.ui.common.failedPrefix}${notifyFailureText(e, n.errors, t.ui.join.paren)}`);
  const delReceiver = useMutation(deleteNotifyReceiverMutation());
  const delRule = useMutation(deleteNotifyRuleMutation());
  const expire = useMutation(expireNotifySilenceMutation());
  const delCondition = useMutation(deleteConditionMutation());

  const primary: Partial<Record<NotifyTab, { label: string; open: Dialog }>> = {
    recv: { label: n.receivers.add, open: { kind: "receiver", editing: null } },
    rule: { label: n.rules.add, open: { kind: "rule", editing: null } },
    cond: { label: u.cond.add, open: { kind: "condition", editing: null } },
    silence: { label: n.silences.add, open: { kind: "silence" } },
    maintenance: { label: t.ui.maintenance.add, open: { kind: "window", seed: "blank" } },
  };
  const action = primary[tab];
  const add = action && (
    tab === "maintenance" ? <AddWindowButton onAdd={() => setDialog(action.open)} /> : <Btn variant="primary" small icon="plus" onClick={() => setDialog(action.open)}>{action.label}</Btn>
  );
  const actions = action && (mode === "real" ? add : <LockedAction need="notify.manage">{action.label}</LockedAction>);
  const focus = Number(params.get("window") ?? "");

  return (
    <SettingsFrame section="notify" mode={mode} actions={actions}>
      <Tabs
        value={tab}
        onChange={(next) => router.replace(paths.notify(next), { scroll: false })}
        tabs={NOTIFY_TABS.map((value) => ({ value, label: u.tabs[value] }))}
      />
      {tab === "now" && <OutlineTab mode={mode} />}
      {tab === "recv" && <ReceiversTab mode={mode} onEdit={(r) => setDialog({ kind: "receiver", editing: r })} onEditSmtp={(s) => setDialog({ kind: "smtp", saved: s })} onDelete={(r) => setDialog({ kind: "deleteReceiver", target: r })} />}
      {tab === "rule" && <RulesTab mode={mode} onEdit={(r) => setDialog({ kind: "rule", editing: r })} onDelete={(r) => setDialog({ kind: "deleteRule", target: r })} onTest={() => setDialog({ kind: "ruleTest" })} />}
      {tab === "cond" && <ConditionsTab mode={mode} onEdit={(c) => setDialog({ kind: "condition", editing: c })} onDelete={(c) => setDialog({ kind: "deleteCondition", target: c })} />}
      {tab === "silence" && <QuietChoice here="silence" />}
      {tab === "silence" && <SilencesTab mode={mode} onExpire={(s) => setDialog({ kind: "expireSilence", target: s })} />}
      {tab === "maintenance" && (
        <MaintenanceTab
          mode={mode}
          focusId={focus > 0 ? focus : null}
          onExample={() => setDialog({ kind: "window", seed: "example" })}
          onAction={(what, target) => setDialog(what === "edit" ? { kind: "window", seed: target } : { kind: "confirmWindow", action: what, target })}
        />
      )}
      {tab === "sent" && <DeliveriesTab mode={mode} />}
      {tab === "policy" && <PolicyTab mode={mode} />}

      {dialog?.kind === "receiver" && <ReceiverModal editing={dialog.editing} onClose={close} />}
      {dialog?.kind === "smtp" && <SmtpModal saved={dialog.saved} resumed={dialog.draft} guard={(action, draft) => reauth.guard(action, { kind: "smtp", saved: dialog.saved, draft } satisfies Dialog)} onClose={close} />}
      {dialog?.kind === "rule" && <RuleModal editing={dialog.editing} onClose={close} />}
      {dialog?.kind === "ruleTest" && <RuleTestModal onClose={close} />}
      {dialog?.kind === "silence" && <SilenceModal onClose={close} />}
      {dialog?.kind === "window" && <WindowModal seed={dialog.seed} onClose={close} />}
      {dialog?.kind === "confirmWindow" && <WindowConfirm action={dialog.action} target={dialog.target} onClose={close} />}
      {dialog?.kind === "condition" && <ConditionModal editing={dialog.editing} onClose={close} />}
      {dialog?.kind === "deleteCondition" && (
        <ConfirmModal
          danger
          title={u.cond.deleteTitle}
          confirm={t.ui.common.delete}
          pending={delCondition.isPending}
          onClose={close}
          onConfirm={() =>
            delCondition.mutate(
              { id: dialog.target.id, clusterId: dialog.target.clusterId },
              { onSuccess: () => { toast(u.cond.deletedToast); close(); }, onError: () => toast.error(u.cond.modal.failed) },
            )
          }
        >
          <p className="sm mut">{fill(u.cond.deleteBody, { name: dialog.target.name })}</p>
        </ConfirmModal>
      )}
      {dialog?.kind === "deleteReceiver" && (
        <ConfirmModal
          danger
          title={n.receivers.deleteConfirmTitle}
          confirm={t.ui.common.delete}
          pending={delReceiver.isPending}
          onClose={close}
          onConfirm={() => delReceiver.mutate(dialog.target.id, { onSuccess: () => { toast(n.receivers.deletedToast); close(); }, onError: failure })}
        >
          <p className="sm mut">{fill(n.receivers.deleteConfirmMessage, { name: dialog.target.name })}</p>
        </ConfirmModal>
      )}
      {dialog?.kind === "deleteRule" && (
        <ConfirmModal
          danger
          title={n.rules.deleteConfirmTitle}
          confirm={t.ui.common.delete}
          pending={delRule.isPending}
          onClose={close}
          onConfirm={() => delRule.mutate(dialog.target.id, { onSuccess: () => { toast(n.rules.deletedToast); close(); }, onError: failure })}
        >
          <p className="sm mut">{fill(n.rules.deleteConfirmMessage, { name: dialog.target.name })}</p>
        </ConfirmModal>
      )}
      {dialog?.kind === "expireSilence" && (
        <ConfirmModal
          title={n.silences.expireConfirmTitle}
          confirm={n.silences.expire}
          pending={expire.isPending}
          onClose={close}
          onConfirm={() => expire.mutate(dialog.target.id, { onSuccess: () => { toast(n.silences.expiredToast); close(); }, onError: failure })}
        >
          <p className="sm mut">{n.silences.expireConfirmMessage}</p>
        </ConfirmModal>
      )}
      {reauth.dialog}
    </SettingsFrame>
  );
}

export default function NotifySettingsPage() {
  return (
    <Suspense>
      <NotifySettings />
    </Suspense>
  );
}
