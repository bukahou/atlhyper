// 接收人的配置：收不收、怎么并进已有的、接口给看什么，都问那一种渠道的说明
package channel

import (
	"encoding/json"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

var log = logger.Module("Notifier.Channel")

// ValidateReceiver 校验新建 / 修改接收人的请求。
//
// requireConfig 为真（新建，或修改时换了种类）时配置必填；为假时没填的保持原值
func ValidateReceiver(req *model.NotifyReceiverRequest, requireConfig bool) error {
	if err := model.ValidateNotifyName(req.Name); err != nil {
		return err
	}
	d, ok := DescriptionOf(req.Type)
	if !ok {
		return InvalidInput("type", model.ProblemNotAllowed, nil, "接收人类型须为 %s", typeChoices())
	}
	return d.Validate(req, requireConfig)
}

// typeChoices 可选的几种：「a 或 b」「a、b 或 c」
func typeChoices() string {
	names := []string{}
	for _, d := range Descriptions() {
		names = append(names, d.Type)
	}
	return joinChoices(names)
}

func joinChoices(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	last := len(names) - 1
	return strings.Join(names[:last], "、") + " 或 " + names[last]
}

// InvalidInput 接收人的哪一格填得不对
func InvalidInput(field, problem string, params map[string]any, format string, args ...any) error {
	return model.NewInputProblem(model.ErrInvalidNotifyInput, field, problem, params, format, args...)
}

// MergeConfig 把请求里的配置并进接收人（没填的保持原值）。请求先经过 ValidateReceiver
func MergeConfig(receiver *database.NotifyReceiver, req *model.NotifyReceiverRequest) {
	if d, ok := DescriptionOf(receiver.Type); ok {
		receiver.Config = d.Merge(receiver, req)
	}
}

// ShowConfig 填上接口里给看的配置；不认得的一种不填
func ShowConfig(receiver *database.NotifyReceiver, item *model.NotifyReceiver) {
	if d, ok := DescriptionOf(receiver.Type); ok {
		d.Show(receiver, item)
	}
}

// DecodeConfig 读出一种渠道自己的配置。没有、读不懂时为零值（按没填处理）
func DecodeConfig[T any](receiver *database.NotifyReceiver) T {
	var config, none T
	if receiver.Config == "" {
		return none
	}
	if err := json.Unmarshal([]byte(receiver.Config), &config); err != nil {
		// 原因里可能带着配置的片段，不写
		log.Error("接收人配置读不懂，按未配置处理", "id", receiver.ID, "type", receiver.Type)
		return none
	}
	return config
}

// EncodeConfig 一种渠道自己的配置写成存库的样子。写不出来是那个结构定错了，当场退出，不存一份残缺的
func EncodeConfig(config any) database.NotifyReceiverConfig {
	text, err := json.Marshal(config)
	if err != nil {
		panic("接收人配置写不成 JSON：" + err.Error())
	}
	return database.NotifyReceiverConfig(text)
}

// EscapeControl 把 & < > 转义：有的渠道拿它们当控制字符（<!channel>、<链接|文字>）
func EscapeControl(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
}
