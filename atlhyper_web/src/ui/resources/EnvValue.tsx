"use client";

/** 一个环境变量的值：引用写来自哪里；字面值由后端裁剪，没权限的、谁都不给看的各写明原因 */
import type { components } from "@/types/api.gen";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { Icon } from "@/ui/primitives/icons";
import { NeedText } from "@/ui/states/Locked";

export function EnvValue({ env }: { env: components["schemas"]["DetailEnv"] }) {
  const { t } = useI18n();
  const d = t.ui.resources.detail;
  if (env.valueFrom) return <span className="mut2">{fill(d.envFrom, { ref: env.valueFrom })}</span>;
  if (env.withheld)
    return (
      <span className="mut2">
        <Icon name="lock" /> {t.ui.credentials.own.env}
      </span>
    );
  if (env.valueHidden)
    return (
      <span className="mut2">
        <Icon name="lock" /> <NeedText need="workload.env.read" text={d.envHidden} />
      </span>
    );
  return <span className="mono">{env.value ?? ""}</span>;
}
