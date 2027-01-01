// atlhyper_master_v2/model/cronjob.go
// CronJob Web API 响应类型（camelCase JSON tag，扁平结构）
package model

// CronJobItem CronJob 列表项
type CronJobItem struct {
	Name               string `json:"name"`
	Namespace          string `json:"namespace"`
	Schedule           string `json:"schedule"`
	Suspend            bool   `json:"suspend"`
	ActiveJobs         int32  `json:"activeJobs"`
	LastScheduleTime   string `json:"lastScheduleTime"`
	LastSuccessfulTime string `json:"lastSuccessfulTime"`
	CreatedAt          string `json:"createdAt"`
	Age                string `json:"age"`
	// LastRun 最近一次跑的情况；集群里还没有它创建的 Job 时为 null
	LastRun *CronJobLastRun `json:"lastRun"`
	// NextRunAt 下一次在什么时候跑（RFC 3339）；暂停了或表达式读不懂时为 null
	NextRunAt *string `json:"nextRunAt"`
}
