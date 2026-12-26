package atlhyper_master_v2

import "time"

// 随机生成的情形不逐个写答案，只写「平台不该有的表现」。每一条都拿生成器知道的真相来判：
// 各服务每一刻能接请求的副本数、真实的失败比例、真的慢了几倍、真的来了多少请求、哪台节点失联。
// 门槛都在这个文件里。「明显的故障」与「没有故障」之间留着空档：落在空档里的不判，只计数。
//
// ⛔ 门槛按值班的人的期望定，不照放出来的结果改；要改时单独一个提交，写明原来的为什么不对

// obviousTrouble 一种「谁看都是故障」的样子：连续这样 lasts 这么久就算数
type obviousTrouble struct {
	name string
	// lasts 至少连续这么久；requests 这段时间里至少该有这么多个请求（请求太少时谁也看不出来，不判）
	lasts    time.Duration
	requests float64
	// openWithin / toldWithin 从开始这样算起，最晚多久该有事件、该告诉人
	openWithin, toldWithin time.Duration
}

var (
	// 一个能接请求的副本都没有
	troubleDown = obviousTrouble{name: "全断", lasts: 5 * time.Minute, openWithin: 7 * time.Minute, toldWithin: 12 * time.Minute}
	// 先停再起的发布本来就要断一下：过了 K8s 判发布没有进展的十分钟还断着才算故障（与检测情形里「停旧起新的发布」同一条线）
	troubleRelease = obviousTrouble{name: "全断", lasts: 12 * time.Minute, openWithin: 12 * time.Minute, toldWithin: 17 * time.Minute}
	// 坏一阵好一阵：每次坏半分钟以上、坏着的时间占三分之一以上（blinkingShare）。值班的人的期望与检测情形里「坏一分钟好一分钟」相同
	troubleBlinking = obviousTrouble{name: "忽好忽坏", lasts: 15 * time.Minute, openWithin: 15 * time.Minute, toldWithin: 20 * time.Minute}
	// 失败的比例一直在 obviousFailing 以上
	troubleFailing = obviousTrouble{name: "大量失败", lasts: 10 * time.Minute, requests: 100, openWithin: 12 * time.Minute, toldWithin: 20 * time.Minute}
	// 耗时一直在平时的 obviousSlow 倍以上
	troubleSlow = obviousTrouble{name: "慢了几倍", lasts: 20 * time.Minute, requests: 200, openWithin: 22 * time.Minute, toldWithin: 30 * time.Minute}
	// 一个请求都没有，而平时这段时间该来 requests 个
	troubleSilent = obviousTrouble{name: "请求归零", lasts: 15 * time.Minute, requests: 150, openWithin: 17 * time.Minute, toldWithin: 25 * time.Minute}
	// 节点失联（从断开那一刻算，不是从被标成不就绪算）
	troubleNode = obviousTrouble{name: "节点失联", lasts: 5 * time.Minute, openWithin: 7 * time.Minute, toldWithin: 12 * time.Minute}
)

const (
	obviousFailing = 0.20
	obviousSlow    = 3.0
	blinkingShare  = 1.0 / 3
	// slowerByMs 慢的那几倍折成 P95 至少多出这么多毫秒：几毫秒的服务慢三倍，用的人感觉不到
	slowerByMs = 50.0
	// starvedLeft 上游自己收到的请求只剩平时的这么多，它调用的服务跟着少请求就不算另一件事
	starvedLeft = 0.5
	// briefGood 一直坏着、中间好这么一小会儿的不算断开：反复崩溃的容器每次起来会就绪几秒
	briefGood = 30 * time.Second

	// calmAfter 故障修好、数据断了又回来之后这么久之内新开的事件不算误报：各种读数看的是最近十五分钟
	calmAfter = 20 * time.Minute
	// toldAfter 修好之后这么久之内发的通知还算是那件故障的（恢复通知要等确认）
	toldAfter = 75 * time.Minute
	// slightTrouble 虽然没有安排故障，可是真的坏过这么久、这么多（发布时断了一下之类）：开了不算误报，算说不清
	slightTroubleLasts = time.Minute
	slightFailing      = 0.02

	// badBeforeClear 写成已恢复之前的这么久里一直明显坏着，就是没好就写已恢复
	badBeforeClear = 10 * time.Minute
	// clearWithin 修好之后最晚这么久该写成已恢复
	clearWithin = 40 * time.Minute

	// mostNotices 同一件故障最多几条通知（含恢复、含提醒）
	mostNotices = 5
	// apartBefore / apartAfter 前后这么久里没有别的相干的故障，才判归组与条数：挨得近的分不清该算谁的
	apartBefore, apartAfter = 30 * time.Minute, 60 * time.Minute

	// 通知里的数与真相差多少算不对：开始的时刻、恢复通知里的持续时间；失败比例、P95 用倍数
	startOff, lastsOff = 10 * time.Minute, 15 * time.Minute
	ratioOff           = 2.0
)

// 不该有的表现
const (
	wrongFalse      = "没有故障却开了中以上的事件"
	wrongFalseTold  = "没有故障却发了通知"
	wrongMissed     = "明显的故障没开事件"
	wrongLate       = "明显的故障开得晚"
	wrongSilent     = "明显的故障没告诉人"
	wrongToldLate   = "明显的故障告诉得晚"
	wrongFalseClear = "没好就写成已恢复"
	wrongNoClear    = "修好四十分钟还没恢复"
	wrongNoisy      = "一件故障通知超过五条"
	wrongSplit      = "一件故障开成互不相干的几起"
	wrongRoot       = "源头没指到坏的那个"
	wrongMerged     = "不相干的归成了一起"
	wrongStart      = "通知里开始的时刻不对"
	wrongLasts      = "通知里持续多久不对"
	wrongNumber     = "通知里的数不对"
	wrongUnstable   = "同一份输入两次结果不同"
)

// 说不清、只计数的
const (
	unclearLow     = "只开了低"
	unclearTrouble = "没安排故障但真的坏过"
	unclearFault   = "不够明显的故障，没开事件"
	unclearFew     = "请求太少，看不出来"
	unclearGap     = "正好数据断着或主控重启"
	unclearBriefly = "刚够明显就好了，没来得及"
	// 请求归零，同时调用它的服务也在出问题：看着像是上游带的，单独说不说都有道理
	unclearUpstream = "请求归零，上游同时也在坏"
	// 不算错，数一数
	asideRaised = "第一条通知只说严重度升高，没说出了什么事"
)
