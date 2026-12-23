/**
 * 计划内的中断（事先就知道会断的：发布时先停旧的再起新的、维护时段里、先封锁再下线的节点）的中文文案。日文在 ui-expected-ja.ts。
 * {cause} 是原因（发布 checkout / 维护时段「每周重启」），由 cause 与名字拼出。
 */
import type { components } from "@/types/api.gen";

type Schemas = components["schemas"];
type Kind = Schemas["IncidentExpected"]["kind"];
type OverdueReason = Schemas["ExpectedOverdueDetail"]["reason"];

export const expectedZh = {
  tag: "计划内",
  cause: { rollout: "发布 {label}", window: "维护时段「{label}」", cordon: "维护节点 {label}" } satisfies Record<Kind, string> as Record<Kind, string>,
  /** 没有名字时（看的人没有权限看时段名） */
  causeUnnamed: { rollout: "发布", window: "维护时段", cordon: "维护节点" } satisfies Record<Kind, string> as Record<Kind, string>,
  list: {
    title: "计划内的中断",
    count: "计划内的中断 {n} 起",
    /** 最近一次（后端把同一次的合起来给）：{cause} 原因，{at} 最早那一起什么时候开始，{total} 带出几起，{d} 断了多久；One = 只有一起 */
    round: {
      liveOne: "正在断：{cause}，{at} 开始",
      live: "正在断：{cause}，{at} 开始，带出 {total} 起",
      pastOne: "最近一次：{cause}，{at} 起断了 {d}",
      past: "最近一次：{cause}，{at} 开始，带出 {total} 起，每起断了 {d}",
      pastOneUnknown: "最近一次：{cause}，{at} 开始",
      pastUnknown: "最近一次：{cause}，{at} 开始，带出 {total} 起",
      span: "{a}到 {b}",
      joiner: "，",
      states: { ongoing: "{n} 起还断着", recovered: "{n} 起已恢复", clearing: "{n} 起已经回落、正在确认", lost: "{n} 起失联关闭、不知道有没有恢复", overdue: "{n} 起转成了正常故障" },
      stateOne: { recovered: "已恢复", clearing: "已经回落，正在确认", lost: "失联关闭，不知道有没有恢复", overdue: "转成了正常故障" },
      stateAll: { recovered: "都已恢复", clearing: "都已经回落、正在确认", lost: "都因失联关闭，不知道有没有恢复", overdue: "都转成了正常故障" },
    },
    hint: "事先就知道会断的，不是故障：不通知、不自动调查，不算进上面的数",
    open: "只看计划内的",
    back: "回到全部事件",
    sorted: "按最近一次出问题的时间排",
    empty: "没有计划内的中断",
  },
  /** 统计卡「最近 7 天」的说明里那一句 */
  notCounted: "不含计划内的 {n} 起",
  notice: {
    active: {
      rollout: "计划内的中断：正在{cause}。这种发布先停旧的再起新的，中间一定会断。",
      window: "计划内的中断：现在是{cause}，这段时间出的问题是预期内的。",
      cordon: "计划内的中断：正在{cause}。它先被封锁、之后才下线，不当故障。",
    } satisfies Record<Kind, string> as Record<Kind, string>,
    activeRule: "不通知、不自动调查。到 {until} 还没恢复，就转成正常故障，照常通知和调查。",
    /** 已经不断了：先说原因，后面接现在怎样（正在确认 / 恢复了 / 失联关闭） */
    past: {
      rollout: "计划内的中断：{cause}时先停旧的再起新的，中间一定会断。{now}",
      window: "计划内的中断：出在{cause}里。{now}",
      cordon: "计划内的中断：{cause}时先封锁、再下线的。{now}",
    } satisfies Record<Kind, string> as Record<Kind, string>,
    clearing: "已经回落，正在确认。",
    clearingRule: "不通知、不自动调查。确认恢复后就关闭；确认之前又断、又不在计划内的，转成正常故障。",
    /** 维护时段还没结束时：{until} 时段结束的时刻 */
    clearingWindowRule: "不通知、不自动调查。确认恢复后，到时段结束（{until}）关闭。",
    recovered: "已经恢复。",
    lost: "因失联关闭，不知道有没有恢复。",
    endedRule: "没有通知、没有自动调查，也不算进故障的统计。",
    overdue: "原来按计划内的中断算（{cause}），{at} 转成正常故障：{why}。",
    overdueNoReason: "原来按计划内的中断算（{cause}），{at} 转成正常故障。",
    overdueRule: "从那一刻起照常通知、调查，也算进故障的统计；编号、开始时刻和时间线都保留。",
  },
  /** 页顶那条右边的按钮：去设置里看这条维护时段 */
  viewWindow: "看这条时段",
  overdueReason: {
    rollout_failed: "发布失败",
    still_down: "发布完成后还没恢复",
    deadline: "超过发布的期限还没完成",
    not_covered: "恢复之后又断了一次，这一次不在计划内",
    other_signal: "同一个对象又出了别的问题",
    cannot_tell: "到点了读不到数据，确认不了有没有恢复",
    window_ended: "维护时段结束时还没恢复",
    node_not_back: "节点下线满 15 分钟还没回来",
  } satisfies Record<OverdueReason, string> as Record<string, string>,
  timeline: {
    overdue: "计划内的中断转成正常故障（{cause}）：{why}",
    overdueNoReason: "计划内的中断转成正常故障（{cause}）",
    recovered: "确认恢复",
    closed: "事件关闭（计划内的中断不另外观察：确认恢复后就关闭，维护时段里的到时段结束时关闭）",
  },
  postmortemNotReady: "计划内的中断不需要复盘；恢复后仍可以起草。",
};
