package wording

// PlanWaitingMixed 一条里几份方案要人做的事不一样（有的等批准，有的要去别处改）
const PlanWaitingMixed = "mixed"

// PlanWaitingCopy 有方案在等人的通知怎么说；要改什么与方案页同一种写法。
// One / Many / Kind 按要人做什么取：空串 = 等批准，其余是 model.PlanEdit*；Many 另有 PlanWaitingMixed
type PlanWaitingCopy struct {
	One           map[string]string // {change}（Because 已接在里面）
	Many          map[string]string // {n} {change} {more}
	Kind          map[string]string // 「变化」那一行
	WhereRepo     string            // {repo} {path} {edits}
	Where         string            // {edits}：读不到在哪个仓库的
	WhereEdit     string            // {field} {value}
	WhereHPA      string            // {name} {min} {max} {current}
	UntilManual   string            // 要去别处改的什么时候作废
	Because       string            // {change} {why}
	Change        map[string]string // 要改什么，与方案页同一种写法：{object} {container} {n} {image} {items} {service}
	ChangeShort   map[string]string // 第一行里写短一些的：不带容器与镜像
	Resource      string            // {part} {key} {value}
	ResourceParts map[string]string // requests / limits
	ResourceKeys  map[string]string // cpu / memory
	Until         string            // 没人批会怎样
	UntilNew      string            // 同上，又查出新的结论也作废的
}

var zhPlanWaiting = PlanWaitingCopy{
	One: map[string]string{
		"": "有一个方案等你批准：{change}", "git": "有一个方案要你去 git 里改：{change}", "hpa": "有一个方案要你去改 HPA：{change}",
	},
	Many: map[string]string{
		"": "有 {n} 个方案等你批准：{change}；另有 {more} 个", "git": "有 {n} 个方案要你去 git 里改：{change}；另有 {more} 个",
		"hpa": "有 {n} 个方案要你去改 HPA：{change}；另有 {more} 个", PlanWaitingMixed: "有 {n} 个方案等你处理：{change}；另有 {more} 个",
	},
	Kind:        map[string]string{"": "方案等你批准", "git": "方案要你去 git 里改", "hpa": "方案要你去改 HPA"},
	WhereRepo:   "{repo} 的 {path} 下，{edits}（归 Argo CD 管，在集群里改会被改回）",
	Where:       "这个对象在 git 里的清单，{edits}（归 Argo CD 管，在集群里改会被改回）",
	WhereEdit:   "{field} 改成 {value}",
	WhereHPA:    "HPA {name} 的最少 / 最多副本数（现在是 {min}–{max}，跑着 {current} 个）；副本数归它管，直接调会被改回",
	UntilManual: "这起事件关闭，或者又查出了新的结论，这份方案就作废；没有别的期限",
	Because:     "{change}（原因：{why}）",
	Change: map[string]string{
		"scale": "把 {object} 的副本数改成 {n}", "update_image": "把 {object} 的 {container} 换成镜像 {image}", "restart": "滚动重启 {object}",
		"set_resources": "把 {object} 的 {container} 的{items}", "rollback_image": "把 {object} 的 {container} 回到上一次的镜像 {image}",
		"capture_profile": "抓一次 {service} 的剖析（只读，不改任何东西）",
	},
	ChangeShort: map[string]string{
		"update_image": "给 {object} 换镜像", "set_resources": "把 {object} 的{items}", "rollback_image": "把 {object} 回到上一次的镜像",
		"capture_profile": "抓一次 {service} 的剖析（只读）",
	},
	Resource:      "{part}{key}改成 {value}",
	ResourceParts: map[string]string{"requests": "请求", "limits": "上限"},
	ResourceKeys:  map[string]string{"cpu": " CPU ", "memory": "内存"},
	Until:         "这起事件关闭时还没批就作废，没有别的期限",
	UntilNew:      "这起事件关闭时还没批，或者又查出了新的结论，就作废；没有别的期限",
}

var jaPlanWaiting = PlanWaitingCopy{
	One: map[string]string{
		"": "承認待ちのプランが 1 件あります：{change}", "git": "git での変更が必要なプランが 1 件あります：{change}", "hpa": "HPA の変更が必要なプランが 1 件あります：{change}",
	},
	Many: map[string]string{
		"": "承認待ちのプランが {n} 件あります：{change}。ほか {more} 件", "git": "git での変更が必要なプランが {n} 件あります：{change}。ほか {more} 件",
		"hpa": "HPA の変更が必要なプランが {n} 件あります：{change}。ほか {more} 件", PlanWaitingMixed: "対応待ちのプランが {n} 件あります：{change}。ほか {more} 件",
	},
	Kind:        map[string]string{"": "プランの承認待ち", "git": "git での変更が必要", "hpa": "HPA の変更が必要"},
	WhereRepo:   "{repo} の {path} で、{edits}（Argo CD の管理下にあり、クラスター側で変えても元に戻されます）",
	Where:       "このオブジェクトの git 上のマニフェストで、{edits}（Argo CD の管理下にあり、クラスター側で変えても元に戻されます）",
	WhereEdit:   "{field} を {value} にする",
	WhereHPA:    "HPA {name} の最小 / 最大レプリカ数（いまは {min}–{max}、稼働中 {current} 件）。レプリカ数は HPA が管理しており、直接変えても元に戻されます",
	UntilManual: "このインシデントがクローズするか、新しい調査結果が出ると無効になります（ほかに期限はありません）",
	Because:     "{change}（理由：{why}）",
	Change: map[string]string{
		"scale": "{object} のレプリカ数を {n} にする", "update_image": "{object} の {container} をイメージ {image} に替える", "restart": "{object} をローリング再起動する",
		"set_resources": "{object} の {container} の{items}する", "rollback_image": "{object} の {container} を前回のイメージ {image} に戻す",
		"capture_profile": "{service} のプロファイルを 1 回取得する（読み取りのみ、変更なし）",
	},
	ChangeShort: map[string]string{
		"update_image": "{object} のイメージを替える", "set_resources": "{object} の{items}する", "rollback_image": "{object} を前回のイメージに戻す",
		"capture_profile": "{service} のプロファイルを 1 回取得する（読み取りのみ）",
	},
	Resource:      "{key}{part}を {value} に",
	ResourceParts: map[string]string{"requests": "要求", "limits": "上限"},
	ResourceKeys:  map[string]string{"cpu": "CPU ", "memory": "メモリ"},
	Until:         "承認されないままこのインシデントがクローズすると無効になります（ほかに期限はありません）",
	UntilNew:      "承認されないままこのインシデントがクローズするか、新しい調査結果が出ると無効になります（ほかに期限はありません）",
}

var enPlanWaiting = PlanWaitingCopy{
	One: map[string]string{
		"": "A plan is waiting for your approval: {change}", "git": "A plan needs a change in git: {change}", "hpa": "A plan needs a change to the HPA: {change}",
	},
	Many: map[string]string{
		"": "{n} plans are waiting for your approval: {change}, and {more} more", "git": "{n} plans need changes in git: {change}, and {more} more",
		"hpa": "{n} plans need changes to the HPA: {change}, and {more} more", PlanWaitingMixed: "{n} plans need you: {change}, and {more} more",
	},
	Kind:        map[string]string{"": "Plan waiting for approval", "git": "Plan needs a change in git", "hpa": "Plan needs a change to the HPA"},
	WhereRepo:   "Under {path} in {repo}: {edits} (managed by Argo CD, a change made in the cluster gets reverted)",
	Where:       "In this object’s manifest in git: {edits} (managed by Argo CD, a change made in the cluster gets reverted)",
	WhereEdit:   "set {field} to {value}",
	WhereHPA:    "The minimum and maximum replicas of HPA {name} (now {min}–{max}, {current} running). It owns the replica count, so setting the count directly gets reverted",
	UntilManual: "The plan lapses when this incident closes, or when a new investigation reaches a conclusion; there is no other deadline",
	Because:     "{change} (because: {why})",
	Change: map[string]string{
		"scale": "scale {object} to {n} {n|replica|replicas}", "update_image": "change the image of {container} in {object} to {image}", "restart": "restart {object} (rolling)",
		"set_resources": "set {items} for {container} in {object}", "rollback_image": "roll back {container} in {object} to the previous image {image}",
		"capture_profile": "capture a profile of {service} (read-only, nothing is changed)",
	},
	ChangeShort: map[string]string{
		"update_image": "change the image of {object}", "set_resources": "set {items} for {object}", "rollback_image": "roll back {object} to its previous image",
		"capture_profile": "capture a profile of {service} (read-only)",
	},
	Resource:      "{key} {part} to {value}",
	ResourceParts: map[string]string{"requests": "request", "limits": "limit"},
	ResourceKeys:  map[string]string{"cpu": "CPU", "memory": "memory"},
	Until:         "If nobody approves it before this incident closes; there is no other deadline",
	UntilNew:      "If nobody approves it before this incident closes, or a new investigation reaches a conclusion; there is no other deadline",
}
