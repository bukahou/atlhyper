package record

// durationText 用时的单位写法，键名与页面（ui-incidents-zh.ts 的 duration 一节）相同
var durationText = map[string]string{
	"s": "{n} 秒", "m": "{n} 分钟", "h": "{h} 小时 {m} 分钟", "hOnly": "{h} 小时", "d": "{d} 天 {h} 小时", "dOnly": "{d} 天",
}

// 一分钟、一小时、一天各多少秒
const (
	minuteSeconds = 60
	hourSeconds   = 60 * minuteSeconds
	daySeconds    = 24 * hourSeconds
)

// durationWords 用时（秒）→ 话：不到 1 分钟写秒；不到 1 小时写分钟（四舍五入，满 59 分 30 秒进成 1 小时）；
// 不到 1 天写几小时几分钟；再长写几天几小时，零头为零的那一段不写。没有值写「—」。
// 与页面的 durationLabel（lib/incident/format.ts）同一套规则，由 testdata/durations.json 两边各核一遍
func durationWords(seconds *int64) string {
	if seconds == nil {
		return noneText
	}
	sec := max(0, *seconds)
	switch {
	case sec < minuteSeconds:
		return fill(durationText["s"], "n", itoa(sec))
	case sec < hourSeconds:
		if minutes := (sec + minuteSeconds/2) / minuteSeconds; minutes < 60 {
			return fill(durationText["m"], "n", itoa(minutes))
		}
		return fill(durationText["hOnly"], "h", "1")
	case sec < daySeconds:
		hours, minutes := sec/hourSeconds, sec%hourSeconds/minuteSeconds
		if minutes == 0 {
			return fill(durationText["hOnly"], "h", itoa(hours))
		}
		return fill(durationText["h"], "h", itoa(hours), "m", itoa(minutes))
	}
	days, hours := sec/daySeconds, sec%daySeconds/hourSeconds
	if hours == 0 {
		return fill(durationText["dOnly"], "d", itoa(days))
	}
	return fill(durationText["d"], "d", itoa(days), "h", itoa(hours))
}
