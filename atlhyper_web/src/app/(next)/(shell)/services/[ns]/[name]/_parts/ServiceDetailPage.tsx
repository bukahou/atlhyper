"use client";

/**
 * 服务详情（/services/{namespace}/{name}?tab=&env=）：标题与状态、环境、页签（概览、接口、运行时、K8s 事件、配置），
 * 整页数据来自一个详情接口；最近的变更按同名工作负载取。没有链路数据的服务标题旁标出来，链路那几块显示各自的空状态。
 * 没带 env 而这个服务有几个环境时，后端不合在一起算（environmentRequired），页面先让人在标题里选环境。
 * 地址里的名字也可以是 K8s Service 名：后端认成链路里的那个服务，标题写链路里的名字并标出从哪个 Service 认到的。
 */
import { useIdentity } from "@/ui/identity/useIdentity";
import { ServiceTile } from "@/ui/identity/Tile";
import { useParams, useRouter, useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import type { ServiceDetailView } from "@/api/observe-services";
import { insightQuery } from "@/queries/insight";
import { serviceDetailQuery } from "@/queries/services";
import { InsightLine } from "@/ui/insight/InsightLine";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { asOfText } from "@/ui/services/as-of";
import type { Tone } from "@/types/tone";
import { Btn, Pill, Tag } from "@/ui/primitives/basic";
import { Card, Empty, PageHeader, Tabs } from "@/ui/primitives/layout";
import { RecentChanges } from "@/ui/resources/RecentChanges";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { isNotFound } from "@/lib/view-error";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths, SERVICE_TABS, type ServiceTab } from "@/lib/paths";
import { ServiceCalls } from "./ServiceCalls";
import { ServiceChartsWithReleases } from "./ServiceReleases";
import { ServiceConfig } from "./ServiceConfig";
import { ServiceEvents } from "./ServiceEvents";
import { ServiceOperations, TopOperations } from "./ServiceOperations";
import { ServiceNoTracesNote, ServicePodResources } from "./ServicePodResources";
import { ServiceProfiles } from "./ServiceProfiles";
import { ServiceRuntimeTab } from "./ServiceRuntime";
import { isLongPreset, uiRangeParams, useLongUiRange, type LongUiRange } from "@/ui/hooks/useUiRange";
import { ServiceAbnormal, UsualRanges } from "./ServiceAbnormal";
import { detailRange, showsHistory } from "./service-history";
import { ServiceHistoryCharts } from "./ServiceHistory";
import { ServiceSlowTraces } from "./ServiceSlowTraces";
import { SamplingTag } from "@/ui/services/SamplingTag";
import { ServiceEnvironments } from "./ServiceEnvironments";
import { ServiceK8sTag } from "./ServiceK8sTag";
import { ServiceConformance } from "./ServiceConformance";
import { ServiceCodeSource } from "./ServiceCodeSource";
import { AskButton } from "@/ui/ask/AskButton";
import { isOutside, namespaceText } from "@/ui/services/outside";
import { OutsideTag } from "@/ui/services/OutsideTag";

const toneOf = (t: string): Tone => (t === "warn" || t === "crit" || t === "ok" ? t : "");
/** 详情现在看的环境（后端标的 current）；这段时间没有链路数据、不知道是哪个时为 undefined（运行时、慢请求不按环境筛） */
const currentEnv = (v: ServiceDetailView): string | undefined => v.environments.find((e) => e.current)?.name;

export function ServiceDetailPage() {
  const { t } = useI18n();
  const s = t.ui.services;
  const d = s.detail;
  const params = useParams<{ ns: string; name: string }>();
  const ns = decodeURIComponent(params.ns ?? "");
  const name = decodeURIComponent(params.name ?? "");
  const router = useRouter();
  const search = useSearchParams();
  const raw = search.get("tab");
  const tab: ServiceTab = SERVICE_TABS.includes(raw as ServiceTab) ? (raw as ServiceTab) : "overview";
  // 带了 env（含空值 = 未标环境）才按环境看；不带时后端定
  const env = search.has("env") ? (search.get("env") ?? "") : undefined;
  useCrumbs([{ label: s.crumb, href: paths.services() }, { label: name }]);
  const identityOf = useIdentity();
  const { clusterId } = useCurrentCluster();
  const now = useNow(60_000);
  const chosen = useLongUiRange();
  const range = detailRange(chosen);
  const query = useQuery(serviceDetailQuery(clusterId, ns, name, uiRangeParams(range), env));
  const insight = useQuery(insightQuery("service", clusterId, `${ns}/${name}`, true, uiRangeParams(range), env !== undefined ? { env } : undefined));
  const detail = query.data;
  const status = detail?.service.status;
  const w = detail?.workload;
  // 标题与跳转用链路里的名字（地址里给的可以是 K8s Service 名）；还没读到时先写地址里的
  const shownNs = detail?.service.namespace ?? ns;
  const shownName = detail?.service.name ?? name;
  // 只有 404 算「没有这个服务」；其余错误照常显示取数失败与重试
  const notFound = !detail && isNotFound(query.error);

  // 顶上那句说有问题时，标题旁不标「正常」（状态只看风险分，那句还看发布后变没变坏、Pod 与用量）
  const doubted = status?.tone === "ok" && (insight.data?.tone === "warn" || insight.data?.tone === "crit");

  const title = (
    <span className="row wrap">
      <span className="svc-title">
        <ServiceTile of={identityOf({ name: shownName, namespace: shownNs, environment: env ?? detail?.service.environment })} />
        <span className="mono">{shownName}</span>
      </span>
      {status && !doubted && <Pill tone={toneOf(status.tone)}>{s.status[status.code] ?? status.code}</Pill>}
      {detail && !detail.service.traced && !detail.environmentRequired && <Tag>{detail.seenInTraces ? s.untraced.idleTag : s.untraced.tag}</Tag>}
      <Tag line>{namespaceText(shownNs, s)}</Tag>
      {detail && <OutsideTag outside={detail.service.outside} />}
      {detail?.viaK8sService && <Tag line>{fill(s.k8s.via, { name: `${detail.viaK8sService.namespace}/${detail.viaK8sService.name}` })}</Tag>}
      {detail && <SamplingTag sampling={detail.service.sampling} />}
      {detail && <ServiceEnvironments detail={detail} tab={tab} />}
      {detail && <ServiceK8sTag service={detail.service} />}
      {w && <Tag line>{fill(d.workloadTag, { kind: t.ui.resources.kinds[w.kind] ?? w.kind, ready: w.ready, desired: w.desired })}</Tag>}
    </span>
  );
  return (
    <main className="content">
      <PageHeader
        className="c12"
        title={title}
        desc={detail?.seenInTraces ? asOfText(detail.window, s.asOf, now) : ""}
        actions={
          <span className="row wrap">
            <Btn small icon="trace" href={paths.traces({ name: shownName, namespace: ns, env })}>{d.traces}</Btn>
            <Btn small icon="logs" href={paths.logs({ name: shownName, namespace: ns, env })}>{d.logs}</Btn>
            <AskButton>{d.ask}</AskButton>
          </span>
        }
      />
      {!notFound && <InsightLine query={insight} />}
      <Tabs
        className="c12"
        value={tab}
        onChange={(next) => router.replace(paths.service(ns, name, next, env), { scroll: false })}
        tabs={[
          { value: "overview", label: d.tabs.overview },
          { value: "operations", label: d.tabs.operations, count: detail?.operationsUnread ? undefined : detail?.operations.length },
          { value: "runtime", label: d.tabs.runtime },
          // 抓剖析、K8s 事件、配置都要有 Pod 与工作负载：跑在外面的机器上的没有
          ...(isOutside(shownNs)
            ? []
            : [
                { value: "profiles" as const, label: d.tabs.profiles },
                { value: "events" as const, label: d.tabs.events, count: detail?.events.length },
                { value: "config" as const, label: d.tabs.config },
              ]),
        ]}
      />
      {notFound ? (
        <Card className="c12">
          <Empty>{d.notFound}</Empty>
          <div className="card-bd">
            <Btn small href={paths.services()}>{s.title}</Btn>
          </div>
        </Card>
      ) : !detail ? (
        <Card className="c12">
          <QueryBlock query={query} range={range} requireCluster>
            {() => null}
          </QueryBlock>
        </Card>
      ) : detail.environmentRequired ? (
        <Card className="c12">
          <Empty>{s.env.required}</Empty>
        </Card>
      ) : (
        <ServiceBody detail={detail} tab={tab} env={env} range={chosen} />
      )}
    </main>
  );
}

/** 页签下面的内容（数据都在详情接口里；最近的变更按服务的工作负载另取） */
function ServiceBody({ detail: v, tab, env, range }: { detail: ServiceDetailView; tab: ServiceTab; /** 地址里带的环境 */ env: string | undefined; range: LongUiRange }) {
  const ns = v.service.namespace;
  const { color } = useIdentity()(v.service);
  if (tab === "operations") return <><WeekOnly detail={v} range={range} of="operations" /><ServiceOperations service={{ name: v.service.name, namespace: ns, env: currentEnv(v) }} operations={v.operations} unread={v.operationsUnread} /></>;
  if (tab === "runtime") return <><WeekOnly detail={v} range={range} of="runtime" /><ServiceRuntimeTab namespace={ns} name={v.service.name} env={currentEnv(v)} color={color} /></>;
  if (!v.service.outside && tab === "events") return <ServiceEvents detail={v} />;
  if (!v.service.outside && tab === "config") return <ServiceConfig detail={v} />;
  if (!v.service.outside && tab === "profiles") return <ServiceProfiles namespace={ns} service={v.service.name} env={currentEnv(v)} />;
  return <Overview detail={v} range={range} operationsHref={paths.service(ns, v.service.name, "operations", env)} />;
}

/**
 * 概览：先是现在好不好（不正常的指标、三张图与发布），再是谁调它与它调谁、哪个接口慢、最近改了什么，最后才是 Pod、代码来源、接入体检。
 * 没有内容的不出现：跑在外面的机器上的没有 Pod、变更、代码来源；认不出工作负载的没有 Pod 与变更。
 */
function Overview({ detail: v, range, operationsHref }: { detail: ServiceDetailView; range: LongUiRange; operationsHref: string }) {
  const { t } = useI18n();
  const d = t.ui.services.detail;
  const { namespace: ns, name, traced, outside } = v.service;
  const env = currentEnv(v);
  const { color } = useIdentity()(v.service);
  // 工作负载在落点的 K8s 命名空间里（与服务的命名空间是两回事；后端按对应规则认）
  const k8sNs = v.service.k8s?.namespace ?? ns;
  const workload = outside ? null : v.workload;
  const calls = v.callers.length + v.callees.length + v.entryHosts.length + v.calleesUnresolved.peers > 0;
  const history = showsHistory(range, v.operationsFrom);
  return (
    <>
      <ServiceAbnormal items={v.abnormal} ranges={v.ranges} />
      {history && <ServiceHistoryCharts detail={v} env={env} range={range} />}
      {traced ? !history && <ServiceChartsWithReleases detail={v} /> : (
        // 没有统计：三张空图收成一行说明
        <>
          <ServiceNoTracesNote namespace={outside ? "" : k8sNs} workload={workload} seenInTraces={v.seenInTraces} />
          <div className="c12"><UsualRanges items={v.abnormal} ranges={v.ranges} onCharts={false} /></div>
        </>
      )}
      <WeekOnly detail={v} range={range} of="overview" />
      {calls && <ServiceCalls callers={v.callers} callees={v.callees} unresolved={v.calleesUnresolved} truncated={v.callsTruncated} entryHosts={v.entryHosts} />}
      {traced && <TopOperations service={{ name, namespace: ns, env }} operations={v.operations} unread={v.operationsUnread} failing={v.failingOperations} href={operationsHref} className={calls ? "c7" : "c12"} />}
      {workload && (
        <Card title={d.changes} aside={<span>{d.changesWindow}</span>} className={traced ? "c5" : "c12"}>
          <RecentChanges entity={workload.entity} inCard />
        </Card>
      )}
      {traced && <ServiceSlowTraces service={name} namespace={ns} env={env} className={workload ? "c7" : "c12"} />}
      {!outside && <ServicePodResources namespace={k8sNs} workload={workload} color={color} />}
      {!outside && <ServiceCodeSource namespace={ns} name={name} env={env} />}
      <ServiceConformance namespace={ns} name={name} env={env} />
    </>
  );
}

/** 看得比 7 天更早时写在接口、调用、运行时上面的一句：它们只留 7 天，这里看的是哪一段 */
function WeekOnly({ detail: v, range, of }: { detail: ServiceDetailView; range: LongUiRange; of: "overview" | "operations" | "runtime" }) {
  const { t } = useI18n();
  const w = t.ui.history.weekOnly;
  const now = useNow(60_000);
  const week = isLongPreset(range) || detailRange(range) !== range;
  if (!week && (!v.operationsFrom || of === "runtime")) return null;
  return <p className="c12 mg-no">{week ? w[of] : fill(w.from, { time: shortDateTime(v.operationsFrom, now) })}</p>;
}
