package releasecompare

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// 各种情形写给模型的话；变差过的几种在 outcomeWorse
var outcomeText = map[string]string{
	model.ReleaseWatching:       "刚发布 %d 分钟，还没到看得出的时候",
	model.ReleaseFineSoFar:      "头 %d 分钟没有变差，还没最后定",
	model.ReleaseFine:           "之后没有变差",
	model.ReleaseReplaced:       "%d 分钟后又发了一版，没来得及看出来",
	model.ReleaseFewSamples:     "之后的请求太少，看不出有没有变差",
	model.ReleaseFewAfterSwitch: "看着变差了，但换完之后剩下的请求太少，分不出是换版时的事还是新版的事",
	model.ReleaseNoRequests:     "之后一个请求也没有，看不出有没有变差",
	model.ReleaseNoBaseline:     "发布那时还不知道它平时的样子，判不了有没有变差",
	model.ReleaseUnread:         "前后的数没查到，不知道有没有变差",
}

var outcomeWorse = map[string]string{
	model.ReleaseStillWorse:    "现在还没好",
	model.ReleaseRecovered:     "现在已经好了",
	model.ReleaseUnclear:       "现在的请求太少，看不出好了没有",
	model.ReleaseReplacedWorse: "没等好又发了一版，现在怎么样看后一版",
}

// DescribeOutcome 一个服务在一次发布之后怎么样，写成一句话（AI 工具用）；与总览、服务清单同一份判断，数也写出来
func DescribeOutcome(o model.ReleaseOutcome) string {
	if len(o.Worse) == 0 {
		text := outcomeText[o.State]
		if strings.Contains(text, "%d") {
			return fmt.Sprintf(text, o.Minutes)
		}
		return text
	}
	said := make([]string, 0, len(o.Worse))
	if o.State == model.ReleaseAlreadyWorse || o.State == model.ReleaseAlreadyRecovered {
		return describeAlready(o)
	}
	if o.State == model.ReleaseBlip {
		return describeBlip(o)
	}
	for _, m := range o.Worse {
		if m.Kind == model.ReleaseWorseGone && m.Before != nil {
			said = append(said, fmt.Sprintf("请求几乎没了（每分钟从 %s 个变成 %s 个，和发布前 %d 分钟比；别的服务的请求没有一起少）", trim(*m.Before), trim(m.After), m.Minutes))
			continue
		}
		what, name, unit := "变慢了", map[string]string{"p95Ms": "P95 ", "p99Ms": "P99 "}[m.Metric], " 毫秒"
		if m.Kind == model.ReleaseWorseErrors {
			what, name, unit = "错误变多了", "错误率", "%"
		}
		num := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) + unit }
		var facts []string
		if m.Before != nil {
			facts = append(facts, strings.Replace(fmt.Sprintf("%s从 %s 变成 %s，和发布前 %d 分钟比", name, num(*m.Before), num(m.After), m.Minutes), "毫秒 ", "毫秒", 1))
		} else {
			facts = append(facts, fmt.Sprintf("%s到了 %s", name, num(m.After)))
		}
		if m.Usual != nil {
			facts = append(facts, "平时最多 "+num(*m.Usual))
		}
		said = append(said, what+"（"+strings.Join(facts, "；")+"）")
	}
	return "之后" + strings.Join(said, "、") + "，" + outcomeWorse[o.State]
}

func trim(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// describeAlready 发布之前就在变差的：不是这次发布带来的，之后好没好
func describeAlready(o model.ReleaseOutcome) string {
	said := make([]string, 0, len(o.Worse))
	for _, m := range o.Worse {
		what, more, name, unit := "变慢", "更慢", "P99 ", " 毫秒"
		if m.Kind == model.ReleaseWorseErrors {
			what, more, name, unit = "出错", "更多", "错误率 ", "%"
		}
		num := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) + unit }
		fact := fmt.Sprintf("发布之前就在%s（", what)
		if m.Before != nil {
			fact += fmt.Sprintf("发布前 %d 分钟%s%s，", m.Minutes, name, num(*m.Before))
		}
		fact += fmt.Sprintf("发布后%s", num(m.After))
		if m.Usual != nil {
			fact += "，平时最多 " + num(*m.Usual)
		}
		fact += "）"
		if o.State == model.ReleaseAlreadyRecovered {
			fact += "，之后好了"
		} else {
			fact += "，之后没有" + more
		}
		said = append(said, fact)
	}
	return strings.Join(said, "、") + "，不是这次发布带来的"
}

// describeBlip 只在换版那几分钟变差过，换完就好了
func describeBlip(o model.ReleaseOutcome) string {
	num := func(v *float64) string {
		if v == nil {
			return "-"
		}
		return strconv.FormatFloat(*v, 'f', -1, 64)
	}
	said := make([]string, 0, len(o.Worse))
	for _, m := range o.Worse {
		if m.Kind == model.ReleaseWorseSlower {
			all := ""
			if m.Usual != nil && m.After > *m.Usual { // 之后的请求多了，合起来的 P99 会被冲淡
				all = fmt.Sprintf("发布后合起来到了 %s 毫秒，", num(&m.After))
			}
			said = append(said, fmt.Sprintf("换版时慢了一下（%sP99 平时最多 %s 毫秒，换完之后 %s 毫秒）", all, num(m.Usual), num(m.Settled)))
		} else if s := o.Switching; s != nil {
			said = append(said, fmt.Sprintf("换版时出过错（换版那 %d 分钟里 %d 个请求失败了 %d 个，换完之后错误率 %s%%）", s.Minutes, s.Requests, s.Failed, num(m.Settled)))
		}
	}
	return strings.Join(said, "、") + "，之后没有变差"
}

// DescribeAfter 一条发布之后怎么样：背后只有一个服务时一句，几个时各写名字；没有可说的（别的种类、以前没算过的发布、看不到请求）为空串
func DescribeAfter(it model.ChangeItem, now time.Time) string {
	all := OutcomesOf(it, now)
	if len(all) == 1 {
		return DescribeOutcome(all[0])
	}
	said := make([]string, 0, len(all))
	for _, o := range all {
		said = append(said, o.Name+" "+DescribeOutcome(o))
	}
	return strings.Join(said, "；")
}
