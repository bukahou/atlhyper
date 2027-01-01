"use client";

/**
 * 写一个服务：图标加短名字，停上去看得到完整的名字、应用与环境。凡是写服务名的地方都用它。
 * 别的应用也有这个短名字时，前面写上应用名。
 */
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import type { ServiceRef, ShownIdentity } from "./directory";
import { ServiceTile } from "./Tile";
import { useIdentity } from "./useIdentity";

interface ServiceNameProps extends ServiceRef {
  small?: boolean;
  /** 名字后面写上环境（几个环境的混在一起时） */
  withEnv?: boolean;
}

export function ServiceName({ small, withEnv, ...ref }: ServiceNameProps) {
  return <IdentityName of={useIdentity()(ref)} small={small} withEnv={withEnv} />;
}

/** 身份已经在手里的（依赖图的方块自己带着） */
export function IdentityName({ of, small, withEnv }: { of: ShownIdentity; small?: boolean; withEnv?: boolean }) {
  const title = useIdentityTitle();
  return (
    <span className="svc" title={title(of)}>
      <ServiceTile of={of} small={small} />
      <span className="svc-name">
        {of.shared && <small>{of.app} / </small>}
        <b>{of.short}</b>
      </span>
      {withEnv && <EnvTag of={of} />}
    </span>
  );
}

/** 停上去看到的：完整的名字、是哪个应用、哪个环境 */
export function useIdentityTitle(): (of: ShownIdentity) => string {
  const { t } = useI18n();
  const s = t.ui.identity;
  return (of) => {
    const env = of.environment || (of.unlabeled ? s.unlabeled : "");
    return [of.name, of.app && of.app !== of.name ? fill(s.app, { app: of.app }) : "", env ? fill(s.environment, { env }) : ""].filter(Boolean).join("\n");
  };
}

/** 环境：服务自己写的名字；没有写的照实说。不知道时不显示 */
export function EnvTag({ of }: { of: Pick<ShownIdentity, "environment" | "envGroup" | "unlabeled"> }) {
  const { t } = useI18n();
  const s = t.ui.identity;
  if (!of.environment && !of.unlabeled) return null;
  return (
    <span className={`env${of.envGroup === "production" ? " p" : ""}`} title={of.unlabeled ? s.unlabeledHint : undefined}>
      {of.environment || s.unlabeled}
    </span>
  );
}
