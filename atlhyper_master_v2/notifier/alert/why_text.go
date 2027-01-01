package alert

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

// WhyText 这起事件是什么问题，写成放在「原因：」后面的一小句：「容器反复被终止」「服务 shop/web · 链路错误率升高」。
// object 是正在说的对象（实体键）：主体就是它时不再写一遍名字。写不出问题的用标题
func (a *Alert) WhyText(c *wording.Copy, object string) string {
	f := a.SummaryFacts
	for f != nil && f.Inner != nil {
		f = f.Inner
	}
	what := ""
	switch {
	case f == nil || f.Condition != nil || f.Detector != nil:
	case f.saysMemoryKill():
		what = wording.Fill(c.Now.ContainerIs, "reason", aiops.ReasonWordsIn(c, aiops.SignalContainerCrash, "OOMKilled"))
	case f.Problem != nil:
		what = briefProblem(c, f.Problem)
	}
	if what == "" {
		return a.TitleText(c)
	}
	subject := a.Label(LabelSubject)
	if subject == "" || subject == object {
		return what
	}
	return aiops.DescribeEntityIn(c, subject) + " · " + what
}
