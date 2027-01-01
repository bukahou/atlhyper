// 一种通知渠道的说明，与程序认得哪几种
package channel

import (
	"cmp"
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// Description 一种渠道要交代的。写在它自己的包里（notify/channel/<这一种>），用 Register 登记；
// 别处要按渠道分的事都从这里读，不按名字分支
type Description struct {
	Type  string // 存库与接口里的名字（接收人的 type）
	Order int    // 列出可选的几种时的先后，从 1 起

	// 接收人要填什么。配置整份加密后落库，库不看里面是什么，写与读都在这里

	// Validate 请求里属于它的那一段收不收；required = 必须填（新建，或修改时换了种类）。
	// ⛔ 报错只说哪一项不对，不带填进来的内容
	Validate func(req *model.NotifyReceiverRequest, required bool) error
	// Merge 请求里的那一段并进接收人已有的配置：没填的保持原值
	Merge func(receiver *database.NotifyReceiver, req *model.NotifyReceiverRequest) database.NotifyReceiverConfig
	// Show 接口里给看的那一段。⛔ 凭据只说有没有填
	Show func(receiver *database.NotifyReceiver, item *model.NotifyReceiver)

	// 正文

	Single, Group string              // 一条、几条合成一条时的模板（text/template），能用的字段见 notify/template 的 messageView
	Format        string              // 写进 Message.Format
	Escape        func(string) string // 它拿来当控制字符的怎么转义；nil = 没有
	BodyLimit     int                 // 正文最多多少个字符，超出的截掉；0 = 不限

	// 怎么发

	UsesMailServer bool // 发的时候要用全局发件设置
	// Open 建发送器；缺了东西发不了时返回 *MissingConfig。mailServer 只在 UsesMailServer 时给，没设置过是 nil
	Open func(receiver *database.NotifyReceiver, mailServer *database.NotifySMTP) (Notifier, error)
	// Secrets 配置里不得写进报错与日志的串；nil = 没有
	Secrets func(receiver *database.NotifyReceiver) []string
}

var registered = map[string]Description{}

// Register 登记一种渠道，在它自己的包的 init 里调用。名字空着、没写全、登记两次都是代码写错了，当场退出
func Register(d Description) {
	if d.Type == "" || d.Validate == nil || d.Merge == nil || d.Show == nil || d.Single == "" || d.Group == "" || d.Open == nil {
		panic("通知渠道的说明没写全：" + d.Type)
	}
	if _, twice := registered[d.Type]; twice {
		panic("通知渠道登记了两次：" + d.Type)
	}
	registered[d.Type] = d
}

// Descriptions 登记了的各种渠道，照 Order 排
func Descriptions() []Description {
	all := make([]Description, 0, len(registered))
	for _, d := range registered {
		all = append(all, d)
	}
	slices.SortFunc(all, func(a, b Description) int { return cmp.Compare(a.Order, b.Order) })
	return all
}

// DescriptionOf 一种渠道的说明；没登记过的 ok 为 false
func DescriptionOf(receiverType string) (d Description, ok bool) {
	d, ok = registered[receiverType]
	return d, ok
}
