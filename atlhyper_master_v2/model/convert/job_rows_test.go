package convert

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

func TestJobItem_ResultAndDuration(t *testing.T) {
	start := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	end := start.Add(90 * time.Second)
	done := &cluster.Job{Complete: true, Succeeded: 1, StartTime: &start, FinishTime: &end}
	if got := JobItem(done); got.Result.Code != model.JobSucceeded || got.DurationSeconds == nil || *got.DurationSeconds != 90 {
		t.Errorf("完成：%+v", got)
	}
	// 还在跑：已经跑了多久（开始到现在）
	recent := time.Now().Add(-5 * time.Minute)
	running := &cluster.Job{Active: 1, StartTime: &recent}
	if got := JobItem(running); got.Result.Code != model.JobRunning || got.DurationSeconds == nil || *got.DurationSeconds < 299 || *got.DurationSeconds > 310 {
		t.Errorf("还在跑：%+v", got)
	}
	// 没开始的没有用时
	if got := JobItem(&cluster.Job{}); got.DurationSeconds != nil {
		t.Errorf("没开始：%+v", got)
	}
	if got := JobItem(&cluster.Job{Failed: 2, Conditions: []cluster.WorkloadCondition{{Type: cluster.JobConditionFailed, Status: "True", Reason: "BackoffLimitExceeded"}}}); got.Result.Code != model.JobFailed {
		t.Errorf("失败：%+v", got)
	}
}

func TestCronJobItemsWithJobs_LastRun(t *testing.T) {
	t1 := time.Date(2026, 11, 30, 4, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	owned := func(name string, start time.Time, ok bool) cluster.Job {
		j := cluster.Job{CommonMeta: model_v3.CommonMeta{Namespace: "data", Name: name, OwnerKind: "CronJob", OwnerName: "backup"}, StartTime: &start}
		if ok {
			j.Complete = true
		} else {
			j.Failed = 1
			j.Conditions = []cluster.WorkloadCondition{{Type: cluster.JobConditionFailed, Status: "True", Reason: "BackoffLimitExceeded"}}
		}
		return j
	}
	crons := []cluster.CronJob{{CommonMeta: model_v3.CommonMeta{Namespace: "data", Name: "backup"}}, {CommonMeta: model_v3.CommonMeta{Namespace: "data", Name: "never"}}}
	got := CronJobItemsWithJobs(crons, []cluster.Job{owned("backup-1", t1, true), owned("backup-2", t2, false)})
	if got[0].LastRun == nil || got[0].LastRun.At != "2026-11-30T05:00:00Z" || got[0].LastRun.Result.Code != model.JobFailed {
		t.Errorf("取开始得最晚的那次：%+v", got[0].LastRun)
	}
	if got[1].LastRun != nil {
		t.Errorf("没有 Job 时为 null：%+v", got[1].LastRun)
	}
}

func TestServiceItem_Pods(t *testing.T) {
	s := &cluster.Service{Backends: &cluster.ServiceBackends{Summary: cluster.BackendSummary{Ready: 2, Total: 3}}}
	if got := ServiceItem(s); got.Pods == nil || got.Pods.Ready != 2 || got.Pods.Total != 3 {
		t.Errorf("%+v", got.Pods)
	}
	if got := ServiceItem(&cluster.Service{}); got.Pods != nil {
		t.Errorf("没有后端信息时为 null")
	}
}
