"use client";

/**
 * 设置 · 关于：版本（主控、页面、各集群 Agent、表结构）、各部分现在的状态（说明由后端的代码出中日文）、开源。
 * 需要 audit.read；没有时整页演示数据 + 横幅。
 */
import { useQuery } from "@tanstack/react-query";
import type { AboutComponent, AboutResponse } from "@/api/about";
import { env } from "@/config/env";
import { useI18n } from "@/i18n/context";
import { aboutQuery } from "@/queries/about";
import { MOCK_ABOUT, MOCK_WEB_VERSION } from "@/mock/about";
import { fill } from "@/ui/format/template";
import { ago, spanText } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Dot } from "@/ui/primitives/basic";
import { Card, Kv } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { SettingsFrame, useSettingsMode } from "@/ui/settings/SettingsFrame";

const REPO_URL = "https://github.com/bukahou/atlhyper";
const TONE = { ok: "ok", warn: "warn", down: "crit", unknown: "" } as const;

export default function AboutPage() {
  const { t } = useI18n();
  const a = t.ui.about;
  const mode = useSettingsMode("audit.read");
  const real = mode === "real";
  const about = useQuery(aboutQuery(real));
  return (
    <SettingsFrame section="about" mode={mode}>
      {real ? (
        <QueryBlock query={about}>{(d) => <AboutView about={d} webVersion={env.appVersion} />}</QueryBlock>
      ) : (
        <AboutView about={MOCK_ABOUT} webVersion={MOCK_WEB_VERSION} />
      )}
      <Card title={a.openSource}>
        <div className="card-bd">
          <p className="sm mut">{a.openSourceBody}</p>
          <p className="sm">
            <a href={REPO_URL} target="_blank" rel="noreferrer">{a.repo} →</a>
          </p>
        </div>
      </Card>
    </SettingsFrame>
  );
}

function AboutView({ about, webVersion }: { about: AboutResponse; webVersion: string }) {
  const { t } = useI18n();
  const a = t.ui.about;
  const now = useNow(30_000);
  const uptime = (seconds: number) => spanText(seconds, a.duration);
  const since = (seconds: number) => ago(new Date(now.getTime() - seconds * 1000).toISOString(), now, t.ui.time.ago);
  const version = (v: string) => (v === "unknown" || v === "" ? a.unknownVersion : v);
  const masterUptime = (now.getTime() - Date.parse(about.master.startedAt)) / 1000;

  const keyLabel = (key: string) => {
    const [kind, cluster = ""] = key.split(":");
    return fill((a.keys as Record<string, string>)[kind] ?? key, { cluster });
  };
  const detailText = (c: AboutComponent) => {
    const p = c.detail.params as Record<string, unknown>;
    return fill(a.codes[c.detail.code], {
      uptime: typeof p.uptimeSeconds === "number" ? uptime(p.uptimeSeconds) : "",
      ago: typeof p.lastSeenSeconds === "number" ? since(p.lastSeenSeconds) : "",
      signals: Array.isArray(p.signals) ? p.signals.join("、") : "",
      provider: typeof p.provider === "string" ? p.provider : "",
    });
  };
  return (
    <>
      <Card title={a.versions}>
        <div className="card-bd">
          <Kv
            rows={[
              [a.atlhyper, <span className="mono" key="v">{version(about.master.version)}</span>],
              [a.master, <span className="mono" key="m">{fill(a.masterLine, { version: version(about.master.version), uptime: uptime(masterUptime) })}</span>],
              [a.web, <span className="mono" key="w">{webVersion}</span>],
              ...about.agents.map((ag): [string, React.ReactNode] => [
                fill(a.agent, { cluster: ag.clusterId }),
                <span className="mono" key={ag.clusterId}>{fill(a.agentLine, { version: version(ag.version), status: ag.status === "online" ? a.online : a.offline })}</span>,
              ]),
              [a.schema, <span className="mono" key="s">{fill(a.schemaLine, { n: about.schemaVersion })}</span>],
            ]}
          />
        </div>
      </Card>
      <Card title={a.components} aside={<span>{a.componentsAside}</span>}>
        {about.components.map((c) => (
          <div className={`inc${c.state === "ok" ? " done" : ""}`} key={c.key}>
            <Dot tone={TONE[c.state]} />
            <b>{keyLabel(c.key)}</b>
            <span>{detailText(c)}</span>
          </div>
        ))}
      </Card>
    </>
  );
}
