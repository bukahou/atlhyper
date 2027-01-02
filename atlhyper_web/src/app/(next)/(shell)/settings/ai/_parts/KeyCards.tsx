"use client";

/** 模型密钥：每把一张卡片，写明是哪家的、发往哪里、哪些模型在用。密钥只给掩码 */
import type { AIKey, ProviderModelInfo } from "@/api/ai-provider";
import { useI18n } from "@/i18n/context";
import { vendorName } from "@/lib/ai/ai-key-form";
import { fill } from "@/lib/format/template";
import { Btn } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { LockedAction } from "@/ui/states/Locked";

export function KeyCards({ keys, models, canWrite, onEdit, onDelete }: { keys: AIKey[]; models: ProviderModelInfo[]; canWrite: boolean; onEdit: (key: AIKey) => void; onDelete: (key: AIKey) => void }) {
  const { t } = useI18n();
  const k = t.ui.credentials.keys;
  if (keys.length === 0) return <section className="card"><div className="empty">{k.empty}</div></section>;
  return (
    <div className="prov">
      {keys.map((key) => (
        <section className="card pad" key={key.id}>
          <b>{key.name || vendorName(models, key.provider, k.vendorSelfHosted)}</b>
          <p className={key.state === "unreadable" || key.state === "needed" ? "sm t-warn" : "sm mut2"}>
            <Icon name="key" /> {key.name && `${vendorName(models, key.provider, k.vendorSelfHosted)} · `}
            {key.state === "set" ? <span className="mono">{key.masked}</span> : k.state[key.state]}
          </p>
          <p className="sm mut2">{key.baseUrl ? fill(k.address, { address: key.baseUrl }) : k.defaultAddress}</p>
          <p className="sm mut2">{key.usedBy.length > 0 ? fill(k.usedBy, { models: key.usedBy.map((u) => u.name).join(t.ui.join.list) }) : k.unused}</p>
          <div className="row">
            {canWrite ? (
              <>
                <Btn small onClick={() => onEdit(key)}>{t.ui.common.edit}</Btn>
                <span className="end"><Btn small variant="ghost" onClick={() => onDelete(key)}>{t.ui.common.delete}</Btn></span>
              </>
            ) : (
              <LockedAction need="ai.settings.write">{t.ui.common.edit}</LockedAction>
            )}
          </div>
        </section>
      ))}
    </div>
  );
}
