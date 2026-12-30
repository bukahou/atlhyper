"use client";

/**
 * 「服务」页签：一行一个服务（命名空间，服务名，环境），缺来源的在前（后端排好）；搜索与「只看缺的」是已加载数据的即时筛选。
 * 各项的依据、状态、提示都按后端给的码取说法。
 */
import { useState } from "react";
import type { CodeSourceList, ServiceCodeSource } from "@/api/code";
import { useI18n } from "@/i18n/context";
import { filterSources, serviceKey } from "@/lib/code-sources";
import { fill } from "@/ui/format/template";
import { Btn, SwitchField, Tag } from "@/ui/primitives/basic";
import { Hint } from "@/ui/primitives/Hint";
import { LongText } from "@/ui/primitives/LongText";
import { Card, Empty } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { LockedAction } from "@/ui/states/Locked";

export function ServiceSourcesCard({ list, canManage, onRegister, onRemove }: {
  list: CodeSourceList;
  canManage: boolean;
  onRegister: (row: ServiceCodeSource) => void;
  onRemove: (row: ServiceCodeSource) => void;
}) {
  const { t } = useI18n();
  const c = t.ui.codeSources;
  const [query, setQuery] = useState("");
  const [onlyMissing, setOnlyMissing] = useState(false);
  const rows = filterSources(list.data, query, onlyMissing);
  const s = list.summary;
  const aside = fill(c.summary, { services: s.services, found: s.found, partial: s.partial, none: s.none }) + (s.conflicts > 0 ? fill(c.conflicts, { n: s.conflicts }) : "");
  return (
    <Card title={c.tabs.services} aside={<><span>{aside}</span><Hint><b className="w5">{c.lead}</b>{t.ui.join.sentence}{c.leadBody}</Hint></>}>
      <div className="card-bd row wrap">
        <input className="input" value={query} onChange={(e) => setQuery(e.target.value)} placeholder={c.search} aria-label={c.search} />
        <SwitchField on={onlyMissing} onChange={setOnlyMissing} label={c.onlyMissing} />
      </div>
      {list.data.length === 0 ? (
        <Empty>{c.empty}</Empty>
      ) : rows.length === 0 ? (
        <Empty>{c.noMatch}</Empty>
      ) : (
        <Table
          label={c.tabs.services}
          dense
          stack
          columns={[
            { key: "service", header: c.colService, width: "minmax(140px,1.1fr)", wrap: true },
            { key: "state", header: c.colState, width: "112px" },
            { key: "repo", header: c.colRepo, width: "minmax(180px,1.6fr)", wrap: true },
            { key: "live", header: c.colLive, width: "minmax(130px,1fr)", wrap: true },
            { key: "ops", header: "", width: "minmax(176px,auto)", align: "right" },
          ]}
          rows={rows.map((r) => ({ key: serviceKey(r), cells: cellsOf(r) }))}
        />
      )}
    </Card>
  );

  function cellsOf(r: ServiceCodeSource) {
    const tone = r.state === "found" ? "" : r.state === "partial" ? "warn" : "crit";
    return {
      service: (
        <span>
          <span className="mono">{r.namespace}/{r.service}</span>
          <span className="xs mut2"> · {r.environment || c.noEnv}</span>
          {!r.seen && <span className="xs mut2"> · {c.notSeen}</span>}
        </span>
      ),
      state: (
        <span className="row wrap">
          <Tag tone={tone}>{c.state[r.state]}</Tag>
          {r.missing.map((m) => <Tag line key={m}>{c.missing[m]}</Tag>)}
        </span>
      ),
      repo: (
        <span className="stack">
          {r.repoUrl ? (
            <a className="mono" href={r.repoUrl} target="_blank" rel="noreferrer">{r.repo || r.repoUrl}</a>
          ) : (
            <span className="mut2">—</span>
          )}
          {(r.repoBasis || r.subdir) && (
            <span className="xs mut2">
              {[r.repoBasis ? fill(c.basisLine, { basis: c.basis[r.repoBasis] }) : "", r.subdir ? fill(c.subdirLine, { subdir: r.subdir }) : ""].filter(Boolean).join(" · ")}
            </span>
          )}
          {c.readable[r.readable] && r.readable !== "ok" && <span className="xs mut2">{c.readable[r.readable]}</span>}
          {r.conflict && (
            <span className="xs t-warn">
              {fill(c.conflict, { registered: r.conflict.registered.repo, discovered: r.conflict.discovered.repo || r.conflict.discovered.repoUrl,
                basis: r.conflict.discovered.basis ? c.basis[r.conflict.discovered.basis] : "" })}
            </span>
          )}
          {r.hints.length > 0 && <LongText>{r.hints.map((h) => c.hints[h]).join("\n")}</LongText>}
        </span>
      ),
      live: r.live.revisions.length === 0 ? (
        <span className="mut2">{c.noRevision}</span>
      ) : (
        <span className="stack">
          {r.live.rolling && <Tag line>{c.rolling}</Tag>}
          {r.live.revisions.map((v) => (
            <span key={v.revision}>
              <span className="mono">{r.live.pods > 0 ? fill(c.revisionPods, { rev: v.short, pods: v.pods }) : v.short}</span>
              {v.basis && <span className="xs mut2"> · {c.basis[v.basis]}</span>}
            </span>
          ))}
        </span>
      ),
      ops: !canManage ? (
        <LockedAction need="github.manage">{c.register}</LockedAction>
      ) : r.registration ? (
        <span className="row" style={{ justifyContent: "flex-end" }}>
          <Btn small onClick={() => onRegister(r)}>{c.editRegistration}</Btn>
          <Btn small variant="ghost" onClick={() => onRemove(r)}>{c.removeRegistration}</Btn>
        </span>
      ) : (
        <Btn small onClick={() => onRegister(r)}>{c.register}</Btn>
      ),
    };
  }
}
