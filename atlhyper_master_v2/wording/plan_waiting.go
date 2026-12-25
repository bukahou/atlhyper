package wording

// PlanWaitingCopy 有方案在等人批准的通知怎么说；要改什么与方案页同一种写法
type PlanWaitingCopy struct {
	One           string            // {change}（Because 已接在里面）
	Many          string            // {n} {change} {more}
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
	One:     "有一个方案等你批准：{change}",
	Many:    "有 {n} 个方案等你批准：{change}；另有 {more} 个",
	Because: "{change}（原因：{why}）",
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
	One:     "承認待ちのプランが 1 件あります：{change}",
	Many:    "承認待ちのプランが {n} 件あります：{change}。ほか {more} 件",
	Because: "{change}（理由：{why}）",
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
	One:     "A plan is waiting for your approval: {change}",
	Many:    "{n} plans are waiting for your approval: {change}, and {more} more",
	Because: "{change} (because: {why})",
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
