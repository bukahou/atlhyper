"use client";

/**
 * 连不上后端时的几种说法：顶上那一条、还没有数据的那一块、权限还不知道时的那一块。
 * 「连不上」与「没有集群」「没权限」是三回事（判断在 lib/connection），断着时一律说连不上、连上后自动刷新。
 */
import { useI18n } from "@/i18n/context";
import { useAuthStore } from "@/store/authStore";
import { useConnectionStore } from "@/store/connectionStore";
import { shortDateTime } from "@/lib/format/time";
import { fill } from "@/lib/format/template";
import { Icon } from "@/ui/primitives/icons";

/** 毫秒时刻 → 界面上的短时刻（今天只写几点几分） */
export const momentText = (ms: number) => shortDateTime(new Date(ms).toISOString(), new Date());

/** 顶上那一条：断着时出现，连上自动消失；页面滚动时也留在顶栏下面 */
export function ConnectionBanner() {
  const { t } = useI18n();
  const { down, lastOkAt } = useConnectionStore();
  if (!down) return null;
  const s = t.ui.states.connection;
  return (
    <div className="banner conn" role="alert">
      <i className="spin" aria-hidden="true" />
      <span>
        <b>{s.lost}</b>
        {lastOkAt !== null && <small>{fill(s.showing, { time: momentText(lastOkAt) })}</small>}
      </span>
    </div>
  );
}

/** 还没有数据可显示、又连不上（或集群列表没取到）时，那一块写什么 */
export function ConnectionLost({ title }: { title?: string }) {
  const { t } = useI18n();
  const down = useConnectionStore((st) => st.down);
  const s = t.ui.states.connection;
  return (
    <div className="lock" role="status">
      <Icon name="alert" />
      <b>{down ? s.title : (title ?? s.notAnswered)}</b>
      <span>{s.autoRetry}</span>
    </div>
  );
}

/** 权限还没取到时的那句话：在取写「正在确认权限」，没取到写原因，⛔ 都不写成没有权限 */
export function useAccessPendingText(): string {
  const { t } = useI18n();
  const failed = useAuthStore((st) => st.meFailures > 0);
  const down = useConnectionStore((st) => st.down);
  if (!failed) return t.ui.states.checkingAccess;
  return down ? t.ui.states.connection.title : t.ui.states.connection.accessUnknown;
}

/** 权限还没取到时占住那一块 */
export function AccessPending() {
  const failed = useAuthStore((st) => st.meFailures > 0);
  const { t } = useI18n();
  const text = useAccessPendingText();
  if (failed) return <ConnectionLost title={t.ui.states.connection.accessUnknown} />;
  return (
    <div className="lock" aria-busy="true">
      <span>{text}</span>
    </div>
  );
}
