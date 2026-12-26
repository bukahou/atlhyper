package wording

// one_cause.go 一个原因弄坏一片：同一分钟一起坏的、共同的入口、共同的数据库或外部地址

// OneCauseCopy 合成的那一条怎么说
type OneCauseCopy struct {
	Shared          map[string]string // 几处共同的那一处是哪一种（aiops.Shared*）→ {name}
	Together        string            // {targets}：说不出共同点
	TogetherShared  string            // {shared} {targets}
	Partly          string            // {n} {targets}：有的好了，还没好的
	TitleTogether   string            // {n}
	TitleEntry      string            // {object} {n}
	TitleDependency string            // {shared} {n}
}

var oneCauseZh = OneCauseCopy{
	Shared: map[string]string{
		"database": "都调用数据库 {name}", "external": "都调用集群外面的 {name}", "service": "都调用服务 {name}", "node": "都在节点 {name} 上",
		"release": "刚在命名空间 {name} 里一起发布过", "namespace": "都在命名空间 {name} 里",
	},
	Together:        "多半是同一个原因，源头还不知道：{targets}",
	TogetherShared:  "多半是同一个原因，源头还不知道（它们{shared}）：{targets}",
	Partly:          "{n} 个已经好了，还没好的：{targets}",
	TitleTogether:   "{n} 个对象同一分钟一起坏了",
	TitleEntry:      "{object} 断了，连同经过它的入口一共 {n} 个对象出了问题",
	TitleDependency: "{n} 个对象一起坏了，它们{shared}，它这时候变慢或出错",
}

var oneCauseJa = OneCauseCopy{
	Shared: map[string]string{
		"database": "すべてデータベース {name} を呼び出し", "external": "すべてクラスター外の {name} を呼び出し", "service": "すべてサービス {name} を呼び出し", "node": "すべてノード {name} 上",
		"release": "名前空間 {name} で同時にリリース直後", "namespace": "すべて名前空間 {name} 内",
	},
	Together:        "原因は同じ可能性が高いものの、発生元はまだ不明：{targets}",
	TogetherShared:  "原因は同じ可能性が高いものの、発生元はまだ不明（{shared}）：{targets}",
	Partly:          "{n} 件は復旧。未復旧：{targets}",
	TitleTogether:   "{n} 件の対象が同じ 1 分間に問題",
	TitleEntry:      "{object} が停止。経由する入口を含め {n} 件の対象に問題",
	TitleDependency: "{n} 件の対象に同時に問題。{shared}、そこが遅延またはエラー",
}

var oneCauseEn = OneCauseCopy{
	Shared: map[string]string{
		"database": "all call database {name}", "external": "all call {name} outside the cluster", "service": "all call service {name}", "node": "all run on node {name}",
		"release": "were all just released in namespace {name}", "namespace": "are all in namespace {name}",
	},
	Together:        "Probably one cause, but its source isn’t known yet: {targets}",
	TogetherShared:  "Probably one cause, but its source isn’t known yet (they {shared}): {targets}",
	Partly:          "{n} recovered, still broken: {targets}",
	TitleTogether:   "{n} {n|object|objects} broke within the same minute",
	TitleEntry:      "{object} went down; {n} {n|object|objects} in trouble, the public domains behind it included",
	TitleDependency: "{n} {n|object|objects} broke together; they {shared}, which turned slow or started failing",
}
