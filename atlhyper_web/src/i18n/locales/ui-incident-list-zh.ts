/** 事件列表的中文文案。日文在 ui-incident-list-ja.ts，英文在 ui-incident-list-en.ts */
export const incidentListZh = {
  live: "现在有 {n} 件还没好。",
  calm: "现在没有事件，已经 {d}没出过事。",
  calmPlain: "现在没有事件。",
  sum: { total: "{n} 件 · 最近 7 天", known: "{n} 件查清了原因", median: "多数 {d}内好", common: "最常见：{kind}（{n} 件）" },
  filters: { all: "全部", active: "还没好", unclear: "没查清", repeated: "反复出现", planned: "计划内", more: "更多", resolved: "已结束", unowned: "没人认领", postmortem: "等复盘" },
  repeatedHint: "同一个对象的同一种事，{days} 天里至少 {n} 次、最近 {again} 天又出过；计划内的不算",
  objects: "{n} 个对象",
  repeat: "{days} 天里 {n} 次，上一起 {at}",
  repeatOne: "{days} 天里 {n} 次，都在这一件里",
  col: { when: "什么时候", what: "出了什么事", why: "为什么", lasted: "坏了多久", severity: "多严重" },
  today: "今天 {time}",
  /** {time} 今天的写时分，别的写月日时分 */
  again: "好了又坏过 {n} 次，最近 {at}",
  still: "{d}，还没好",
  stillOne: "还没好",
  cause: {
    unclear: "没查清，还差：{s}", likely: "最可能：{s}", quick: "初步看法：{s}", quickUnclear: "快速看过，还看不出原因", quickOnly: "快速看过一眼", gap: "还差：{s}", none: "没有查", running: "正在查", failed: "没查完",
    planned: "事先就知道会断，不通知、不调查",
    /** 没有权限看结论：只说查没查清 */
    state: { none: "没有查", quick: "只快速看过一眼", quick_unclear: "快速看过，还看不出原因", running: "正在查", failed: "没查完", found: "查清了", partial: "查清了一半", unclear: "没查清" } as Record<string, string>,
  },
  hidden: "原因要「{need}」权限才能看。",
  owner: "{name} 在处理",
  assigned: "已指派给 {name}",
  waiting: "没人认领，通知发出 {d}了",
  fold: "合起来 {n} 个对象，点开看",
  foldClose: "收起",
  source: "源头",
  /** 比源头晚多久 */
  after: "晚 {d}",
  same: "同一刻",
  planned: {
    times: "{days} 天 {n} 次",
    rollout: "{name} 每次发布都会断 {d}左右", rolloutPlain: "{name} 发布时断过",
    window: "维护时段「{name}」里断 {d}左右", windowPlain: "维护时段「{name}」里断过", windowHidden: "维护时段里断过",
    cordon: "节点 {name} 维护时断 {d}左右", cordonPlain: "节点 {name} 维护时断过",
    last: "最近一次 {at}", lastObjects: "最近一次 {at}，断了 {n} 个对象", ongoing: "现在还断着 {n} 个",
    each: "每次约 {d}",
  },
  stats: "更多统计",
  statsHint: "每天几件、谁最常出事、平均多久好",
};
