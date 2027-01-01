package changes

import (
	"encoding/json"

	"AtlHyper/atlhyper_master/shared/model"
)

// JobSucceeded 作业跑成了（detail.result）
const JobSucceeded = "succeeded"

// Routine 平常事：没有人改了什么，也没有出事——作业跑成了、CronJob 按时开始、HPA 自己调的副本数
func Routine(it model.ChangeItem) bool {
	switch it.Kind {
	case KindCronJobStarted:
		return true
	case KindJobFinished:
		return detailField(it.Detail, "result") == JobSucceeded
	case KindScale:
		return detailField(it.Detail, "scaledBy") == ScaledByHPA
	}
	return false
}

func detailField(detail json.RawMessage, key string) string {
	var d map[string]any
	if json.Unmarshal(detail, &d) != nil {
		return ""
	}
	v, _ := d[key].(string)
	return v
}
