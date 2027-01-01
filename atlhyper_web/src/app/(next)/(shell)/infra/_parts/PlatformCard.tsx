"use client";

/**
 * 集群底层：节点之间、磁盘写入、etcd、集群 DNS 各一行（判断与排序在后端）。
 * 四行都正常时收成一行；有一行不正常或不知道、或丢包比平时多时都列出来。
 * 丢包只作参考：采集了才有这一行，⛔ 不影响总的状态；原因写成话，网络插件自己的写法放在悬停里。
 */
import { Fragment, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { platformText, rawReason } from "@/lib/platform/row-text";
import { platformHealthQuery } from "@/queries/platform";
import type { PlatformPhrase, PlatformRow } from "@/types/platform";
import { fill } from "@/lib/format/template";
import { ago } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { paths } from "@/lib/paths";
import type { Tone } from "@/types/tone";
import { Dot, Tag, UiLink } from "@/ui/primitives/basic";
import { Card, CardBody, Kv } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";

const TONES: Record<PlatformRow["tone"], Tone> = { ok: "ok", warn: "warn", crit: "crit", unknown: "" };

export function PlatformCard() {
  const { t } = useI18n();
  const s = t.ui.platform;
  const now = useNow();
  const { clusterId } = useCurrentCluster();
  const query = useQuery(platformHealthQuery(clusterId));
  const d = query.data;
  const seen = d ? [d.fromNode && fill(s.seenFrom, { node: d.fromNode }), d.checkedAt && ago(d.checkedAt, now, t.ui.time.ago)].filter(Boolean).join(" · ") : "";

  const tag = (tone: PlatformRow["tone"]) => <Tag tone={TONES[tone] ?? ""}>{s.tones[tone] ?? s.tones.unknown}</Tag>;
  const text = (phrase: PlatformPhrase) => platformText(phrase, s, t.ui.services.units, now);

  if (d === null || (d?.tone === "ok" && d.drops?.tone !== "warn")) {
    return (
      <Card className="c12">
        <div className="card-ln">
          <span><Dot tone={d ? "ok" : ""} /> {d ? s.fine : s.oldMaster}</span>
          {seen && <span className="dim">{seen}</span>}
        </div>
      </Card>
    );
  }
  return (
    <Card title={s.title} aside={<span>{seen}</span>} className="c12">
      <QueryBlock query={query} requireCluster skeletonLines={4}>
        {(health) => (
          <CardBody className="pfm">
            <Kv
              rows={[
                ...(health?.rows ?? []).map((row): [string, ReactNode] => [
                  s.rows[row.key] ?? row.key,
                  <>
                    {tag(row.tone)} {text(row.text)}
                    {row.incidentId && <> <UiLink href={paths.incident(row.incidentId)}>{s.openIncident}</UiLink></>}
                  </>,
                ]),
                ...(health?.drops ? [health.drops] : []).map((drops): [string, ReactNode] => [
                  s.drops,
                  <>
                    {tag(drops.tone)} {drops.lines.map((line, i) => <Fragment key={i}>{i > 0 && <br />}<span title={rawReason(line)}>{text(line)}</span></Fragment>)}
                  </>,
                ]),
              ]}
            />
          </CardBody>
        )}
      </QueryBlock>
    </Card>
  );
}
