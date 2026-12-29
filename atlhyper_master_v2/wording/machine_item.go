package wording

// ScriptCopy 外面的机器上的脚本失败了、没按时跑时的说法；一句由几段接起来，页面用同样的几段
type ScriptCopy struct {
	Failed     string // {machine} {script}
	FailedCode string // {machine} {script} {code}
	Late       string // {machine} {script}
	RanAt      string // {at} 最近一次什么时候跑的
	Took       string // {time}
	TookUsual  string // {time} {usual}
	Seconds    string // {n}：不到一分钟的
	FirstTime  string // {n}：最近 n 次里第一次失败
	Often      string // {n} {k}
	Every      string // {time}
	LastAt     string // {at}
	SoFar      string // {time} 从那以后多久
	Again      string // 又跑成功了
	RanAgain   string // 又跑了
	Quiet      string // 有人让它不提醒
	Gone       string // 机器上没有它了、定时器停了
}

var zhScript = ScriptCopy{
	Failed:     "机器 {machine} 的脚本 {script} 失败了",
	FailedCode: "机器 {machine} 的脚本 {script} 失败了，退出码 {code}",
	Late:       "机器 {machine} 的脚本 {script} 没有按时跑",
	RanAt:      "{at} 跑的",
	Took:       "用了 {time}",
	TookUsual:  "用了 {time}，平时约 {usual}",
	Seconds:    "{n} 秒",
	FirstTime:  "最近 {n} 次里第一次失败",
	Often:      "最近 {n} 次里失败了 {k} 次",
	Every:      "平时约每 {time}一次",
	LastAt:     "上一次在 {at}",
	SoFar:      "到现在 {time}",
	Again:      "又跑成功了",
	RanAgain:   "又跑了",
	Quiet:      "有人设了不再提醒这个脚本",
	Gone:       "机器上已经没有这个脚本了，或它的定时器停了",
}

var jaScript = ScriptCopy{
	Failed:     "マシン {machine} のスクリプト {script} が失敗しました",
	FailedCode: "マシン {machine} のスクリプト {script} が失敗しました（終了コード {code}）",
	Late:       "マシン {machine} のスクリプト {script} が予定どおりに実行されていません",
	RanAt:      "実行は {at}",
	Took:       "所要時間 {time}",
	TookUsual:  "所要時間 {time}（普段は約 {usual}）",
	Seconds:    "{n} 秒",
	FirstTime:  "直近 {n} 回で初めての失敗",
	Often:      "直近 {n} 回のうち {k} 回失敗",
	Every:      "普段は約 {time}ごとに実行",
	LastAt:     "前回は {at}",
	SoFar:      "それから {time}",
	Again:      "再び成功しました",
	RanAgain:   "再び実行されました",
	Quiet:      "このスクリプトは通知しない設定になりました",
	Gone:       "このスクリプトがマシンからなくなったか、タイマーが停止されました",
}

var enScript = ScriptCopy{
	Failed:     "Script {script} on machine {machine} failed",
	FailedCode: "Script {script} on machine {machine} failed with exit code {code}",
	Late:       "Script {script} on machine {machine} did not run on time",
	RanAt:      "it ran at {at}",
	Took:       "took {time}",
	TookUsual:  "took {time}, usually about {usual}",
	Seconds:    "{n} s",
	FirstTime:  "the first failure in the last {n} runs",
	Often:      "{k} of the last {n} runs failed",
	Every:      "it usually runs about every {time}",
	LastAt:     "the last run was at {at}",
	SoFar:      "that was {time} ago",
	Again:      "it succeeded again",
	RanAgain:   "it ran again",
	Quiet:      "someone turned off the alerts for this script",
	Gone:       "the script is no longer on the machine, or its timer was stopped",
}
