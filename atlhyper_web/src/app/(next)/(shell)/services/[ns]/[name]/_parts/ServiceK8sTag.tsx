"use client";

/**
 * 服务详情标题里的 K8s 落点：服务对到的 K8s 对象在别的 K8s 命名空间里时标出那个命名空间（与服务的命名空间相同时不重复标）；
 * 有链路数据却没对上 K8s 对象时标「没对上 K8s 对象」。落点与认出的依据都由后端给（service.k8s）。
 */
import type { ServiceDetailView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { Tag } from "@/ui/primitives/basic";

export function ServiceK8sTag({ service }: { service: ServiceDetailView["service"] }) {
  const { t } = useI18n();
  const s = t.ui.services.k8s;
  if (!service.traced || service.outside) return null; // 没有链路数据的就是 K8s Service 本身
  if (!service.k8s) return <Tag>{s.none}</Tag>;
  if (service.k8s.namespace === service.namespace) return null;
  return (
    <span title={s.basis[service.k8s.basis] ?? ""}>
      <Tag line>{fill(s.runsIn, { namespace: service.k8s.namespace })}</Tag>
    </span>
  );
}
