"use client";

/**
 * 配置页签：服务的工作负载（后端按服务名对应规则认）的类型、副本、各容器（sidecar 标明）的镜像与资源、配置来自哪些 ConfigMap、环境变量（字面值由后端按权限裁剪）；
 * envFrom 整份引用的 Secret 只写一行名字（键名要能看 Secret 才给，后端不展开）；
 * 操作按钮（Deployment 的调副本 / 重启 / 换镜像）复用资源抽屉的弹窗。
 */
import type { ServiceDetailView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { useCommandSettle } from "@/hooks/useCommandSettle";
import { serviceKeys, changeKeys } from "@/queries/keys-ui";
import { clusterKeys } from "@/queries/keys";
import { fill } from "@/ui/format/template";
import { UiLink } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { Card, Empty, Kv } from "@/ui/primitives/layout";
import { ResourceActions } from "@/ui/resources/ops/ResourceActions";
import { paths } from "@/ui/paths";
import { NeedText } from "@/ui/states/Locked";

export function ServiceConfig({ detail }: { detail: ServiceDetailView }) {
  const { t } = useI18n();
  const c = t.ui.services.detail.config;
  const kinds = t.ui.resources.kinds;
  const settle = useCommandSettle();
  const w = detail.workload;
  if (!w) {
    return (
      <Card title={c.title} className="c12">
        <Empty>{c.noWorkload}</Empty>
      </Card>
    );
  }
  const ns = detail.service.k8s?.namespace ?? detail.service.namespace; // 工作负载在落点的 K8s 命名空间里
  const res = (request: string, limit: string) => fill(c.resources, { request: request || c.unset, limit: limit || c.unset });
  const rows: [string, React.ReactNode][] = [
    [c.kind, `${kinds[w.kind] ?? w.kind} · ${ns}`],
    [c.replicas, fill(c.replicasText, { desired: w.desired, ready: w.ready })],
  ];
  const d = t.ui.resources.detail;
  const nameOf = (ct: (typeof w.containers)[number]) => (ct.sidecar ? fill(d.sidecarName, { name: ct.name }) : ct.name);
  for (const ct of w.containers) {
    const suffix = w.containers.length > 1 ? ` · ${nameOf(ct)}` : "";
    rows.push([c.image + suffix, <span key="i" className="mono">{ct.image}</span>]);
    rows.push([c.cpu + suffix, res(ct.cpuRequest, ct.cpuLimit)]);
    rows.push([c.memory + suffix, res(ct.memoryRequest, ct.memoryLimit)]);
  }
  rows.push([
    c.configMaps,
    w.configMaps.length === 0 ? "—" : (
      <span className="row wrap">
        {w.configMaps.map((cm) => (
          <UiLink key={cm} className="mono" href={paths.resources("configmap", { namespace: ns, name: cm })}>
            {cm}
          </UiLink>
        ))}
      </span>
    ),
  ]);
  rows.push([c.env, fill(c.envCount, { count: w.envCount })]);
  const envRows: [string, React.ReactNode][] = w.containers.flatMap((ct) =>
    ct.envs.map((e): [string, React.ReactNode] => [
      w.containers.length > 1 ? `${e.name} · ${nameOf(ct)}` : e.name,
      e.valueFrom ? (
        <span key={e.name} className="mut2">{fill(d.envFrom, { ref: e.valueFrom })}</span>
      ) : e.valueHidden ? (
        <span key={e.name} className="mut2">
          <Icon name="lock" /> <NeedText need="workload.env.read" text={d.envHidden} />
        </span>
      ) : (
        <span key={e.name} className="mono">{e.value ?? ""}</span>
      ),
    ]),
  );
  const secretLines = w.containers.flatMap((ct) =>
    ct.envFromSecrets.map((name) => ({ key: `${ct.name}/${name}`, text: fill(c.envFromSecret, { name }) + (w.containers.length > 1 ? ` · ${nameOf(ct)}` : "") })),
  );
  return (
    <Card title={c.title} aside={<UiLink href={paths.resources(w.kind, { namespace: ns, name: w.name })}>{c.openResource} →</UiLink>} className="c12" pad>
      <Kv rows={rows} />
      {(envRows.length > 0 || secretLines.length > 0) && (
        <div style={{ marginTop: 14 }}>
          <h3 className="sm">{d.envs}</h3>
          {envRows.length > 0 && <Kv rows={envRows} />}
          {secretLines.map((l) => (
            <p key={l.key} className="sm mut2">
              {l.text}
            </p>
          ))}
        </div>
      )}
      <div style={{ marginTop: 14 }}>
        <ResourceActions
          kind={w.kind}
          target={{ namespace: ns, name: w.name }}
          onSubmitted={(id) => void settle(id, [serviceKeys.all, changeKeys.all, ...(w.kind === "deployment" || w.kind === "statefulset" || w.kind === "daemonset" ? clusterKeys.resourceScope(w.kind) : [])])}
        />
      </div>
    </Card>
  );
}
