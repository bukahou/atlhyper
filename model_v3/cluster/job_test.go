package cluster

import (
	"testing"
	"time"
)

func jobCond(typ, reason, at string) WorkloadCondition {
	return WorkloadCondition{Type: typ, Status: "True", Reason: reason, Message: "msg " + reason, LastTransitionTime: at}
}

// 失败以 Job 的状态条件为准：Failed / FailureTarget 为 True 才算失败。
// 只看失败次数会把「失败过一次、正在退避等下一次重试」（Active 暂时为 0）与「重试后成功」都当成失败
func TestJobIsFailed_ByCondition(t *testing.T) {
	cases := []struct {
		name string
		job  Job
		want bool
	}{
		{"还在跑", Job{Active: 1}, false},
		{"失败过一次、退避等重试", Job{Failed: 1, Active: 0}, false},
		{"重试后成功", Job{Failed: 1, Succeeded: 1, Complete: true, Conditions: []WorkloadCondition{jobCond("Complete", "", "2026-11-02T03:00:00Z")}}, false},
		{"超过重试上限", Job{Failed: 2, Conditions: []WorkloadCondition{jobCond("Failed", "BackoffLimitExceeded", "2026-11-02T03:14:58Z")}}, true},
		{"已判定失败、Pod 还在结束", Job{Failed: 1, Active: 1, Conditions: []WorkloadCondition{jobCond("FailureTarget", "BackoffLimitExceeded", "2026-11-02T02:58:42Z")}}, true},
		{"超过期限", Job{Active: 0, Conditions: []WorkloadCondition{jobCond("Failed", "DeadlineExceeded", "2026-11-02T03:00:00Z")}}, true},
		{"条件为 False", Job{Failed: 1, Conditions: []WorkloadCondition{{Type: "Failed", Status: "False"}}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.job.IsFailed(); got != tc.want {
				t.Errorf("IsFailed() = %v, want %v", got, tc.want)
			}
		})
	}
}

// 失败的时刻取 FailureTarget 与 Failed 里较早的一个（判定失败的那一刻；Failed 要等 Pod 都结束才加上，可能晚十几分钟）；
// 原因与信息取同一条
func TestJobFailure(t *testing.T) {
	j := Job{Failed: 2, Conditions: []WorkloadCondition{
		jobCond("FailureTarget", "BackoffLimitExceeded", "2026-11-02T02:58:42Z"),
		jobCond("Failed", "BackoffLimitExceeded", "2026-11-02T03:14:58Z"),
	}}
	f, ok := j.Failure()
	if !ok {
		t.Fatal("应判失败")
	}
	if want := time.Date(2026, 11, 2, 2, 58, 42, 0, time.UTC); !f.At.Equal(want) {
		t.Errorf("At = %v, want %v", f.At, want)
	}
	if f.Reason != "BackoffLimitExceeded" || f.Message != "msg BackoffLimitExceeded" {
		t.Errorf("原因 = %q / %q", f.Reason, f.Message)
	}

	if _, ok := (&Job{Active: 1}).Failure(); ok {
		t.Error("还在跑的不该有失败")
	}
	// 条件的时间读不出来：仍算失败，时刻为零值（调用方按「不知道什么时候」处理）
	bad := Job{Conditions: []WorkloadCondition{jobCond("Failed", "DeadlineExceeded", "")}}
	if f, ok := bad.Failure(); !ok || !f.At.IsZero() {
		t.Errorf("时间读不出来：ok=%v At=%v", ok, f.At)
	}
}
