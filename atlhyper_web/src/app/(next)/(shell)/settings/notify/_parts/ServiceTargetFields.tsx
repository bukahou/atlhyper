"use client";

/**
 * 服务类条件「看哪个服务」：命名空间与服务名两个可搜索的输入框，选项是后端给的最近一小时链路里的服务
 * （服务名后面写它在 K8s 里的工作负载，两者可能不同）；仍可以手填没出现过的。填的不在选项里时提示一句。
 * 两个输入框一行，说明与提示各自整行写在下面（放进两栏里会被挤成很窄的一列，弹窗跟着变高）。
 */
import type { ConditionList } from "@/api/conditions";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { Field, Note } from "@/ui/primitives/layout";

export function ServiceTargetFields({ services, namespace, name, onChange }: { services: ConditionList["services"]; namespace: string; name: string; onChange: (patch: { namespace?: string; name?: string }) => void }) {
  const { t } = useI18n();
  const m = t.ui.notify.cond.modal;
  const namespaces = [...new Set(services.map((s) => s.namespace))];
  const inNamespace = namespace ? services.filter((s) => s.namespace === namespace) : services;
  const known = services.some((s) => s.namespace === namespace && s.name === name);
  return (
    <>
      <div className="stack" style={{ gap: 6 }}>
        <div className="pform">
          <Field label={m.namespace}>
            <input className="input mono" list="cond-svc-ns" value={namespace} onChange={(e) => onChange({ namespace: e.target.value.trim() })} />
            <datalist id="cond-svc-ns">
              {namespaces.map((ns) => <option key={ns} value={ns} />)}
            </datalist>
          </Field>
          <Field label={m.serviceName}>
            <input
              className="input mono"
              list="cond-svc-name"
              value={name}
              onChange={(e) => {
                const v = e.target.value.trim();
                // 从选项里挑了一个、命名空间还空着时，一并填上它的命名空间
                const picked = !namespace ? services.find((s) => s.name === v) : undefined;
                onChange(picked ? { name: v, namespace: picked.namespace } : { name: v });
              }}
            />
            <datalist id="cond-svc-name">
              {inNamespace.map((s) => <option key={`${s.namespace}/${s.name}`} value={s.name} label={[namespace ? "" : s.namespace, s.workload].filter(Boolean).join(" · ")} />)}
            </datalist>
          </Field>
        </div>
        <small className="xs mut2">{m.servicePickHint}</small>
      </div>
      {namespace !== "" && name !== "" && !known && <Note tone="warn">{fill(m.serviceUnknown, { service: `${namespace}/${name}` })}</Note>}
    </>
  );
}
