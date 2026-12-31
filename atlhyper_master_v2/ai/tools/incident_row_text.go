package tools

// rowFieldsText 一起事件带的各样（incidentRow）里，光看名字看不出意思的说明；两个查事件的工具都带
var rowFieldsText = "severity 是出过的最重的一档，只升不降；peakRisk 是峰值风险分，riskBasis 为 severity 的（条件与自带检测开的）不给，看 severity；" +
	"条件名隐去的 conditionHidden 为真。ownerStatus 为 plan_recovered / plan_unclear 的带 planRecovery（几份方案达标、谁批准的）；plansToVerify 是几份方案的执行结果还等人核实；" +
	"postmortemStatus 是复盘：none 没写 / draft 草稿 / confirmed 定稿 / skipped 不写，还在进行的为空；recurrence 是恢复后又出过几次问题。" +
	"复发过的多给 segments（共几段）、activeSeconds（累计异常秒数：各段相加，不含中间已恢复的时间，不是从开始到现在的跨度；失联关闭的不给，改给 endUnknown 为真——不知道何时结束，不要自己拿关闭时刻算时长）、" +
	"segmentStartedAt（最后一段的开始）、roundStartedAt 与 roundFirstSegment（这一轮的起点、从第几段起：" +
	"往前各段与上一段的恢复相隔不到 " + recurWithinText + " 的算同一轮）；判断什么时候开始、哪些变更在它之前，以 roundStartedAt 为准。" +
	expectedFieldText + coGroupFieldText + blamedFieldText + evidenceGapsFieldText
