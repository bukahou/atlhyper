package cluster

import (
	"time"

	model_v3 "AtlHyper/model_v3"
)

// Job K8s Job 资源模型
type Job struct {
	model_v3.CommonMeta
	Active       int32               `json:"active"`
	Succeeded    int32               `json:"succeeded"`
	Failed       int32               `json:"failed"`
	Complete     bool                `json:"complete"`
	Completions  *int32              `json:"completions,omitempty"`
	Parallelism  *int32              `json:"parallelism,omitempty"`
	BackoffLimit *int32              `json:"backoffLimit,omitempty"`
	Template     PodTemplate         `json:"template"`
	Conditions   []WorkloadCondition `json:"conditions,omitempty"`
	StartTime    *time.Time          `json:"startTime,omitempty"`
	FinishTime   *time.Time          `json:"finishTime,omitempty"`
	// FieldManagers 谁建过、改过它（Master 判作业是谁起的用）；旧版 Agent 不报
	FieldManagers []FieldManager `json:"fieldManagers,omitempty"`
}

func (j *Job) IsRunning() bool  { return j.Active > 0 }
func (j *Job) IsComplete() bool { return j.Complete }

// IsFailed Job 已判定失败（超过重试上限、超过期限、按失败策略等）：以状态条件为准。
// ⛔ 不看失败次数：失败过一次、正在退避等下一次重试时 Active 暂时为 0，重试后成功的 Failed 也大于 0
func (j *Job) IsFailed() bool {
	_, ok := j.Failure()
	return ok
}

// CronJob K8s CronJob 资源模型
type CronJob struct {
	model_v3.CommonMeta
	Schedule string `json:"schedule"`
	// TimeZone spec.timeZone（IANA 名）；没写为空串，按集群控制器的时区（一般是 UTC）
	TimeZone                   string      `json:"timeZone,omitempty"`
	Suspend                    bool        `json:"suspend"`
	ConcurrencyPolicy          string      `json:"concurrencyPolicy,omitempty"`
	SuccessfulJobsHistoryLimit *int32      `json:"successfulJobsHistoryLimit,omitempty"`
	FailedJobsHistoryLimit     *int32      `json:"failedJobsHistoryLimit,omitempty"`
	Template                   PodTemplate `json:"template"`
	ActiveJobs                 int32       `json:"activeJobs"`
	LastScheduleTime           *time.Time  `json:"lastScheduleTime,omitempty"`
	LastSuccessfulTime         *time.Time  `json:"lastSuccessfulTime,omitempty"`
}

func (c *CronJob) IsSuspended() bool   { return c.Suspend }
func (c *CronJob) HasActiveJobs() bool { return c.ActiveJobs > 0 }

// Job 判定失败的两个状态条件：FailureTarget 是控制器判定失败的那一刻（还要等 Pod 结束），
// Failed 是 Pod 都结束后的终态（旧版本集群只有它）
const (
	JobConditionFailed        = "Failed"
	JobConditionFailureTarget = "FailureTarget"
)

// JobFailure Job 失败的时刻与原因（原因是 K8s 的枚举，如 BackoffLimitExceeded、DeadlineExceeded）
type JobFailure struct {
	At      time.Time // 判定失败的时刻；条件的时间读不出来时为零值
	Reason  string
	Message string
}

// Failure Job 失败时的时刻与原因：取 FailureTarget 与 Failed 两个条件里较早为 True 的一个；没有失败时 ok 为 false
func (j *Job) Failure() (f JobFailure, ok bool) {
	for _, c := range j.Conditions {
		if c.Status != "True" || (c.Type != JobConditionFailed && c.Type != JobConditionFailureTarget) {
			continue
		}
		at, err := time.Parse(time.RFC3339, c.LastTransitionTime)
		if err != nil {
			at = time.Time{}
		}
		if !ok || (!at.IsZero() && (f.At.IsZero() || at.Before(f.At))) {
			f = JobFailure{At: at.UTC(), Reason: c.Reason, Message: c.Message}
		}
		ok = true
	}
	return f, ok
}
