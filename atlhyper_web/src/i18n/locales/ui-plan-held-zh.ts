/** 白名单里的方案没有自动执行的原因（后端给的码，事件时间线与审计按它写） */
export const planHeldZh: Record<string, string> = {
  quota_used: "一份调查报告最多自己执行一条，名额已经给了另一条，这一条留在待批准。",
  before_recovery: "依据的调查是事件恢复之前做的，又出问题后才补建，留在待批准。",
  hpa_managed: "对象归 HPA 管，调的副本数会被改回，留在待批准。",
  argo_managed: "对象归开了自动同步或自动纠偏的 Argo CD 管，改了会被改回，留在待批准。",
  target_busy: "同一对象上已有方案在执行或观察，留在待批准。",
  target_missing: "集群最新快照里找不到对象或容器，留在待批准。",
  target_replaced: "对象已被删掉重建，不是方案当初看的那一个，留在待批准。",
  superseded: "来源的调查已被更新的调查取代，方案作废。",
  expired: "事件已关闭，方案作废。",
  plan_state: "方案刚被别人批准或作废了。",
  error: "核对或写入时出错，留在待批准。",
  system_namespace: "对象在系统命名空间或 AtlHyper 自己的命名空间里，那里一律不自动动手，留在待批准。",
  scale_to_zero: "要把副本调到 0，这种改动一律不自动做，留在待批准。",
  unrelated_target: "按 AtlHyper 自己的记录，这个对象和调查的事件没有关系（不是主体、成员、受影响的对象，也不在依赖链上），留在待批准。",
};
