package atlhyper_master_v2

import "time"

// 10001 号起的随机情形另外要用的门槛；与前一万个相同的那些仍在 detection_random_limits_test.go。
//
// ⛔ 按值班的人的期望定，不照放出来的结果改；要改时单独一个提交，写明原来的为什么不对

const (
	// opMatters 一个接口占到请求的这么多，它自己变慢、失败才算这个服务明显坏了
	opMatters = 0.20

	// leakTold 内存一直漏：到上限之前至少这么久告诉人，来得及重启；leakSlowEnough 漏满要这么久以上才判
	// （几个小时内就漏满的，看出它在一直涨的时候已经来不及）
	leakTold       = 20 * time.Minute
	leakSlowEnough = 6 * time.Hour

	// windowTold 维护时段结束时还坏着的，过这么久还没告诉人算晚；时段里才出的不该通知
	windowTold = 10 * time.Minute

	// roughSlack 数据断断续续、迟到的那一段里出的故障，开与告诉都放宽这么多
	roughSlack = 15 * time.Minute
	// roughNotices 数据断断续续的一段，说「监控数据断了」最多几条（断了、好了各一条，再容许一次来回）
	roughNotices = 4

	// 一层层拖垮的：最多几条通知 = 层数 + 这么多（每层一条，加恢复与一次升级）
	chainNotices = 3

	// 认作新的平时之后又变差：最晚多久该开、该告诉人（认下的几项要攒够平时一整个小时的量，比第一次慢）
	acceptedOpen = 45 * time.Minute
	acceptedTold = 60 * time.Minute

	// 恢复之后这么久还没有一条通知说它好了，算没说；这段时间里又坏了的不算
	recoverySaid = 30 * time.Minute
	// 同一起事件的两条通知，写的开始时刻最多差这么多；恢复通知里的持续时间与「从开始到这一条」最多差这么多
	sameStoryOff = 10 * time.Minute
	// 恢复通知之后这么久之内，同一起又发「触发」而没说是又出现的，算前后矛盾
	flipFlop = 10 * time.Minute
	// longTitle 第一行超过这么多个字，手机的通知栏里看不全（约四行）
	longTitle = 120
)

// 不该有的表现：10001 号起才判的
const (
	wrongWindowTold    = "维护时段里才出的也通知了"
	wrongLeakLate      = "内存漏到上限之前没告诉人"
	wrongAcceptedNoise = "认作新的平时之后停在那里又报"
	wrongAcceptedMiss  = "认作新的平时之后又变差没报"
	wrongGapNoisy      = "数据断断续续时反复说监控数据断了"
	wrongCrossCluster  = "两个集群的事混在一条里"

	textNothing   = "通知：第一条没说出了什么事"
	textNumber    = "通知：写的数与真相差一倍以上"
	textObject    = "通知：第一条没提到坏的那个"
	textNoRecover = "通知：恢复了没说"
	textTwoTales  = "通知：同一件事前后两条对不上"
	textLanguage  = "通知：夹着别的语言"
)

// 不算错，数一数
const (
	asideNoNumber = "第一条没有任何数（多少、多久）"
	asideMild     = "整个断了，第一条却写「中」"
	asideLong     = "第一行太长，手机上看不全"
	asideNoAct    = "先坏后好的都在一条里也没说：静静地开了又好"
)
