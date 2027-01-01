"use client";

import type { AIProvider, ProviderModelInfo } from "@/api/ai-provider";
import { aiKnownCodeMessage } from "@/lib/ai/ai-error";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { compactNumber, grouped } from "@/lib/format/number";
import { ago } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Dot, Tag } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { LockedAction } from "@/ui/states/Locked";
import { roleName } from "./role-text";

export function ProviderCards({ providers, models, canWrite, onEdit, onDelete }: { providers: AIProvider[]; models: ProviderModelInfo[]; canWrite: boolean; onEdit: (p: AIProvider) => void; onDelete: (p: AIProvider) => void }) {
  const { t } = useI18n();
  const a = t.ui.ai;
  const now = useNow(60_000);
  if (providers.length === 0) return <section className="card"><div className="empty">{a.empty}</div></section>;
  const vendorName = (vendor: string) => models.find((m) => m.provider === vendor)?.name ?? vendor;
  return (
    <div className="prov">
      {providers.map((p) => {
        const state = p.lastError ? "error" : p.roles.length > 0 ? "inUse" : "idle";
        const tone = state === "error" ? "warn" : state === "inUse" ? "ok" : "";
        return (
          <section className="card pad" key={p.id}>
            <div className="row">
              <span className="nm">
                <Dot tone={tone} />
                <b>{p.name}</b>
              </span>
              <span className="end">
                <Tag tone={tone}>{a.state[state]}</Tag>
              </span>
            </div>
            <p className="sm">
              {vendorName(p.provider)} · <span className="mono">{p.model}</span>
            </p>
            <p className={p.keyState === "unreadable" || p.keyState === "needed" ? "sm t-warn" : "sm mut2"}>
              <Icon name="key" /> {p.keyState === "set" ? <span className="mono">{p.apiKeyMasked}</span> : t.ui.credentials.keys.state[p.keyState]}
            </p>
            <p className="sm mut2">{p.roles.length > 0 ? fill(a.usedFor, { roles: p.roles.map((r) => roleName(r, a)).join(t.ui.join.list) }) : a.idle}</p>
            <p className="sm mut2">
              {fill(a.totals, { calls: grouped(p.totalRequests), tokens: compactNumber(p.totalTokens) })}
              {" · "}
              {p.lastUsedAt ? fill(a.lastUsed, { time: ago(p.lastUsedAt, now, t.ui.time.ago) }) : a.neverUsed}
            </p>
            {p.lastError && <p className="sm t-warn">{fill(a.lastError, { time: p.lastErrorAt ? ago(p.lastErrorAt, now, t.ui.time.ago) : t.ui.common.unknown, error: aiKnownCodeMessage(p.lastError, t.aiops.ai) ?? p.lastError })}</p>}
            <div className="row">
              {canWrite ? (
                <>
                  <Btn small onClick={() => onEdit(p)}>{t.ui.common.edit}</Btn>
                  <span className="end"><Btn small variant="ghost" onClick={() => onDelete(p)}>{t.ui.common.delete}</Btn></span>
                </>
              ) : (
                <LockedAction need="ai.settings.write">{t.ui.common.edit}</LockedAction>
              )}
            </div>
          </section>
        );
      })}
    </div>
  );
}
