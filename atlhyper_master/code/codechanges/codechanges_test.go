package codechanges

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

// 发布前后的镜像按摘要钉住（标签@摘要，OTel Operator 一类工具与按摘要部署的清单都这样写）：标签里的提交号照样认出、按两版比较
func TestChanges_TagAtDigestRelease(t *testing.T) {
	const d1 = "@sha256:1111111111111111111111111111111111111111111111111111111111111111"
	const d2 = "@sha256:2222222222222222222222222222222222222222222222222222222222222222"
	s, gh, _ := setup(rollout("2026-12-03T04:00:00Z", "team/web:3.5.6-aaaaaaa"+d1, "team/web:3.5.7-bbbbbbb"+d2))
	got, err := s.Changes(context.Background(), window)
	if err != nil || got.Method != model.CodeByRelease || len(gh.compared) != 1 || gh.compared[0] != [2]string{"aaaaaaa", "bbbbbbb"} {
		t.Errorf("标签@摘要：%+v %v %v", got, err, gh.compared)
	}
	// 对照：只有摘要、没有标签的认不出提交号，退回按时间
	s, gh, _ = setup(rollout("2026-12-03T04:00:00Z", "team/web"+d1, "team/web"+d2))
	got, err = s.Changes(context.Background(), window)
	if err != nil || got.Method != model.CodeByTimeWindow || len(gh.compared) != 0 {
		t.Errorf("只有摘要：%+v %v", got, err)
	}
}

type fakeGitHub struct {
	compared   [][2]string
	ranged     int
	branches   []string // 按时间列时给的分支或提交
	missingRef string   // 按这个提交列时回 404
	fail       bool     // 比较与按时间列都失败
	compareErr error    // 只有比较失败
}

func (f *fakeGitHub) CompareCommits(_ context.Context, _, base, head string) (*codehost.Comparison, error) {
	f.compared = append(f.compared, [2]string{base, head})
	if f.fail {
		return nil, errors.New("boom")
	}
	if f.compareErr != nil {
		return nil, f.compareErr
	}
	return &codehost.Comparison{Status: codehost.CompareAhead, Commits: []codehost.Commit{
		{SHA: "1111111aaaa", Message: "修 A\n\n细节", Author: "alice", Date: time.Date(2026, 12, 3, 1, 0, 0, 0, time.UTC), URL: "https://github.example/c/1"},
		{SHA: "2222222bbbb", Message: "修 B", Author: "bob", Date: time.Date(2026, 12, 3, 2, 0, 0, 0, time.UTC)},
	}}, nil
}

func (f *fakeGitHub) ListCommits(_ context.Context, _ string, q codehost.CommitQuery) ([]codehost.Commit, error) {
	branch := q.Ref
	f.ranged++
	f.branches = append(f.branches, branch)
	if branch != "" && branch == f.missingRef {
		return nil, fmt.Errorf("%w: list commits (404)", codehost.ErrNotFound)
	}
	if f.fail {
		return nil, errors.New("boom")
	}
	return []codehost.Commit{{SHA: "3333333cccc", Message: "随手改", Author: "carol", Date: time.Date(2026, 12, 3, 3, 0, 0, 0, time.UTC)}}, nil
}

type fakeScope struct{ deny bool }

func (f fakeScope) Check(context.Context, string) error {
	if f.deny {
		return errors.New("私有")
	}
	return nil
}

// regs 内存里的登记
type regs []database.CodeRegistration

func (r regs) List(context.Context) ([]database.CodeRegistration, error) { return r, nil }
func (r regs) Upsert(context.Context, []database.CodeRegistration) error { return nil }
func (r regs) Delete(context.Context, string, string, *string) (bool, error) {
	return false, nil
}

// sourcesOf 按登记认仓库的代码来源（没有镜像标注；规则在 codelocate）
func sourcesOf(snaps SnapshotReader, rows ...database.CodeRegistration) *codelocate.Locator {
	return codelocate.NewCodeLocator(codelocate.Deps{Snapshots: snaps, Registrations: regs(rows)})
}

func regOf(repo, ns, svc string) database.CodeRegistration {
	return database.CodeRegistration{Repo: repo, Namespace: ns, Service: svc}
}

type fakeChanges struct {
	items []model.ChangeItem
	q     model.ChangeListQuery
}

func (f *fakeChanges) ListChanges(_ context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error) {
	f.q = q
	var out []model.ChangeItem
	for _, it := range f.items {
		if it.Entity.Key == q.EntityKey {
			out = append(out, it)
		}
	}
	return &model.ChangeListResponse{Items: out}, nil
}

type fakeSnaps struct{ snap *cluster.ClusterSnapshot }

func (f fakeSnaps) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return f.snap, nil }

func rollout(at, from, to string) model.ChangeItem {
	detail, _ := json.Marshal(map[string]any{"images": []map[string]string{{"container": "app", "from": from, "to": to}}})
	return model.ChangeItem{At: at, Kind: "rollout", Entity: model.ChangeEntity{Key: "shop/deployment/web"}, Detail: detail}
}

func setup(items ...model.ChangeItem) (*Service, *fakeGitHub, *fakeChanges) {
	gh, ch := &fakeGitHub{}, &fakeChanges{items: items}
	snap := &cluster.ClusterSnapshot{
		Services:    []cluster.Service{{Summary: cluster.ServiceSummary{Name: "web", Namespace: "shop"}, Selector: map[string]string{"app": "web"}}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Name: "web-7f", Namespace: "shop", OwnerKind: "Deployment", OwnerName: "web"}}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Name: "web-7f-a", Namespace: "shop", OwnerKind: "ReplicaSet", OwnerName: "web-7f"},
			Labels: map[string]string{"app": "web"}}},
	}
	s := NewCodeChangeService(Deps{GitHub: gh, Scope: fakeScope{}, Sources: sourcesOf(fakeSnaps{snap}, regOf("team/web", "shop", "web")), Changes: ch, Snapshots: fakeSnaps{snap}})
	return s, gh, ch
}

var window = Query{ClusterID: "c1", Namespace: "shop", Service: "web", From: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)}

// 有发布、标签带提交号：按两版的提交号比较；提交按新到旧，说明只留第一行
func TestChanges_ByRelease(t *testing.T) {
	s, gh, ch := setup(rollout("2026-12-03T04:00:00Z", "team/web:dev-aaaaaaa", "team/web:dev-bbbbbbb"))
	got, err := s.Changes(context.Background(), window)
	if err != nil || got.Method != model.CodeByRelease || got.Repo != "team/web" || len(got.Releases) != 1 {
		t.Fatalf("按发布：%+v %v", got, err)
	}
	r := got.Releases[0]
	if len(gh.compared) != 1 || gh.compared[0] != [2]string{"aaaaaaa", "bbbbbbb"} || r.Workload != "shop/deployment/web" || r.Container != "app" ||
		len(r.Commits) != 2 || r.Commits[0].SHA != "2222222" || r.Commits[1].Title != "修 A" {
		t.Errorf("一次发布：%+v %v", r, gh.compared)
	}
	if ch.q.Kinds[0] != "rollout" || !ch.q.From.Equal(window.From.Add(-Lookback)) {
		t.Errorf("在这段时间往前 %s 里找发布：%+v", Lookback, ch.q)
	}
}

// 标签里没有提交号、或这段时间没有发布：按时间列出仓库的提交
func TestChanges_FallbackToTimeWindow(t *testing.T) {
	s, gh, _ := setup(rollout("2026-12-03T04:00:00Z", "team/web:1.4", "team/web:1.5"))
	got, err := s.Changes(context.Background(), window)
	if err != nil || got.Method != model.CodeByTimeWindow || got.Reason != model.CodeNoCommitInTag || len(got.Commits) != 1 || gh.ranged != 1 || len(gh.compared) != 0 {
		t.Errorf("退回按时间：%+v %v", got, err)
	}
	// 标签带着提交号，只是这段时间里没有发布：原因是没有发布，不说标签里没有提交号
	s, gh, _ = setup()
	got, err = s.Changes(context.Background(), window)
	if err != nil || got.Method != model.CodeByTimeWindow || got.Reason != model.CodeNoRelease || gh.ranged != 1 {
		t.Errorf("这段时间没有发布：%+v %v", got, err)
	}
	// 发布前后是同一个提交（只换了镜像仓库或重新构建）：不说标签里没有提交号
	s, _, _ = setup(rollout("2026-12-03T04:00:00Z", "old/web:dev-aaaaaaa", "new/web:dev-aaaaaaa"))
	got, err = s.Changes(context.Background(), window)
	if err != nil || got.Method != model.CodeByTimeWindow || got.Reason != model.CodeSameCommit {
		t.Errorf("前后同一个提交：%+v %v", got, err)
	}
	at := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
	s, gh, _ = setup(rollout("2026-12-03T04:00:00Z", "old/web:dev-aaaaaaa", "new/web:dev-aaaaaaa"))
	got, err = s.Changes(context.Background(), Query{ClusterID: "c1", Namespace: "shop", Service: "web", From: at.Add(-time.Second), To: at.Add(time.Second), ReleaseOnly: true})
	if err != nil || got.Method != model.CodeNone || got.Reason != model.CodeSameCommit || gh.ranged != 0 {
		t.Errorf("只看这次发布、前后同一个提交：%+v %v", got, err)
	}
}

// 按时间列时从线上的提交往回列（不按默认分支：默认分支上可能有还没上线的）、写明用的是哪个；
// 线上提交在仓库里查不到时按默认分支列、不写提交；对照：认不出线上提交时按默认分支
func TestChanges_TimeWindowFromLiveRevision(t *testing.T) {
	s, gh, _ := setup(rollout("2026-12-03T04:00:00Z", "team/web:1.4", "team/web:1.5"))
	snap := s.snapshots.(fakeSnaps).snap
	snap.Pods[0].Containers = []cluster.PodContainerDetail{{Name: "app", SpecImage: "team/web:1.5-ccccccc", Image: "team/web:1.5-ccccccc",
		ImageID: "docker.io/team/web@sha256:cccc000000000000000000000000000000000000000000000000000000000000"}}
	got, err := s.Changes(context.Background(), window)
	if err != nil || got.Method != model.CodeByTimeWindow || got.Revision != "ccccccc" || got.RevisionBasis != "version" || len(gh.branches) != 1 || gh.branches[0] != "ccccccc" {
		t.Errorf("从线上提交往回列：%+v %v %v", got, err, gh.branches)
	}
	s, gh, _ = setup(rollout("2026-12-03T04:00:00Z", "team/web:1.4", "team/web:1.5"))
	s.snapshots.(fakeSnaps).snap.Pods[0].Containers = snap.Pods[0].Containers
	gh.missingRef = "ccccccc"
	got, err = s.Changes(context.Background(), window)
	if err != nil || got.Method != model.CodeByTimeWindow || got.Revision != "" || len(gh.branches) != 2 || gh.branches[1] != "" {
		t.Errorf("线上提交不在仓库里：按默认分支：%+v %v %v", got, err, gh.branches)
	}
	s, gh, _ = setup(rollout("2026-12-03T04:00:00Z", "team/web:1.4", "team/web:1.5"))
	if got, _ := s.Changes(context.Background(), window); got.Revision != "" || len(gh.branches) != 1 || gh.branches[0] != "" {
		t.Errorf("认不出线上提交：按默认分支：%+v %v", got, gh.branches)
	}
}

// 只看某一次发布：不往前多找；标签里没有提交号时不退回按时间，说清原因
func TestChanges_ReleaseOnly(t *testing.T) {
	s, gh, ch := setup(rollout("2026-12-03T04:00:00Z", "team/web:1.4", "team/web:1.5"))
	at := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
	got, err := s.Changes(context.Background(), Query{ClusterID: "c1", Namespace: "shop", Service: "web", From: at.Add(-time.Second), To: at.Add(time.Second), ReleaseOnly: true})
	if err != nil || got.Method != model.CodeNone || got.Reason != model.CodeNoCommitInTag || gh.ranged != 0 || !ch.q.From.Equal(at.Add(-time.Second)) {
		t.Errorf("只看这次发布：%+v %v %+v", got, err, ch.q)
	}
}

// 列不出来时说清原因，不当成「没有改动」
func TestChanges_None(t *testing.T) {
	s, _, _ := setup()
	s.sources = sourcesOf(s.snapshots)
	if got, err := s.Changes(context.Background(), window); err != nil || got.Method != model.CodeNone || got.Reason != model.CodeNoRepo {
		t.Errorf("没有对应的仓库：%+v %v", got, err)
	}
	s, _, _ = setup()
	s.scope = fakeScope{deny: true}
	if got, _ := s.Changes(context.Background(), window); got.Method != model.CodeNone || got.Reason != model.CodeRepoNotAllowed || got.Repo != "team/web" {
		t.Errorf("仓库不能读：%+v", got)
	}
	s, gh, _ := setup(rollout("2026-12-03T04:00:00Z", "team/web:dev-aaaaaaa", "team/web:dev-bbbbbbb"))
	gh.fail = true
	if got, _ := s.Changes(context.Background(), window); got.Method != model.CodeNone || got.Reason != model.CodeGitHubFailed {
		t.Errorf("GitHub 失败：%+v", got)
	}
	if _, err := s.Changes(context.Background(), Query{ClusterID: "c1", Namespace: "shop", Service: "web", From: window.From, To: window.From.Add(8 * 24 * time.Hour)}); !errors.Is(err, ErrInvalidQuery) {
		t.Errorf("时间段太长要拒绝：%v", err)
	}
}

// 标签末尾是日期这类纯数字：形状像提交号，仓库里却没有（GitHub 回 404）。按「标签里没有提交号」处理，退回按时间列
func TestChanges_NumericTagFallsBackToTimeWindow(t *testing.T) {
	s, gh, _ := setup(rollout("2026-12-03T04:00:00Z", "team/web:20261203", "team/web:20261204"))
	gh.compareErr = fmt.Errorf("%w: compare (404)", codehost.ErrNotFound)
	got, err := s.Changes(context.Background(), window)
	if err != nil || got.Method != model.CodeByTimeWindow || got.Reason != model.CodeNoCommitInTag || len(got.Commits) != 1 || gh.ranged != 1 || len(got.Releases) != 0 {
		t.Errorf("退回按时间：%+v %v", got, err)
	}

	// 只看这一次发布：说清标签里没有提交号，不说 GitHub 出错
	s, gh, _ = setup(rollout("2026-12-03T04:00:00Z", "team/web:20261203", "team/web:20261204"))
	gh.compareErr = fmt.Errorf("%w: compare (404)", codehost.ErrNotFound)
	at := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
	got, err = s.Changes(context.Background(), Query{ClusterID: "c1", Namespace: "shop", Service: "web", From: at.Add(-time.Second), To: at.Add(time.Second), ReleaseOnly: true})
	if err != nil || got.Method != model.CodeNone || got.Reason != model.CodeNoCommitInTag || gh.ranged != 0 {
		t.Errorf("只看这次发布：%+v %v", got, err)
	}
}

// 比较出错（不是 404，如 GitHub 暂时 5xx）：不整张卡写「出错」，退回按时间列；按时间也失败才说 GitHub 出错
func TestChanges_CompareErrorFallsBackToTimeWindow(t *testing.T) {
	s, gh, _ := setup(
		rollout("2026-12-03T05:00:00Z", "team/web:dev-bbbbbbb", "team/web:dev-ccccccc"),
		rollout("2026-12-03T04:00:00Z", "team/web:dev-aaaaaaa", "team/web:dev-bbbbbbb"),
	)
	gh.compareErr = errors.New("github compare: HTTP 502")
	got, err := s.Changes(context.Background(), window)
	if err != nil || got.Method != model.CodeByTimeWindow || got.Reason != model.CodeGitHubFailed || len(got.Releases) != 0 || len(got.Commits) != 1 {
		t.Errorf("比较失败退回按时间：%+v %v", got, err)
	}

	s, gh, _ = setup(rollout("2026-12-03T04:00:00Z", "team/web:dev-aaaaaaa", "team/web:dev-bbbbbbb"))
	gh.compareErr = errors.New("github compare: HTTP 502")
	at := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
	got, _ = s.Changes(context.Background(), Query{ClusterID: "c1", Namespace: "shop", Service: "web", From: at.Add(-time.Second), To: at.Add(time.Second), ReleaseOnly: true})
	if got.Method != model.CodeNone || got.Reason != model.CodeGitHubFailed {
		t.Errorf("只看这次发布、GitHub 出错：%+v", got)
	}
}

// 副本为 0（Pod 都没了）：按服务名对应规则照样认出工作负载，找得到这次发布，不说成「标签里没有提交号」
func TestChanges_ReleaseOnlyScaledToZero(t *testing.T) {
	s, _, _ := setup(rollout("2026-12-03T04:00:00Z", "team/web:dev-aaaaaaa", "team/web:dev-bbbbbbb"))
	snap := s.snapshots.(fakeSnaps).snap
	snap.Pods = nil
	snap.Deployments = []cluster.Deployment{{Summary: cluster.DeploymentSummary{Name: "web", Namespace: "shop"}}}
	at := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
	got, err := s.Changes(context.Background(), Query{ClusterID: "c1", Namespace: "shop", Service: "web", From: at.Add(-time.Second), To: at.Add(time.Second), ReleaseOnly: true})
	if err != nil || got.Method != model.CodeByRelease || len(got.Releases) != 1 {
		t.Errorf("副本为 0 也按发布列：%+v %v", got, err)
	}
}

// 变更时间线按工作负载问：仓库按服务名对应规则反查（映射里写的是链路名 web-dev），发布直接按这个工作负载找
func TestChanges_ByWorkload(t *testing.T) {
	s, _, _ := setup(rollout("2026-12-03T04:00:00Z", "team/web:dev-aaaaaaa", "team/web:dev-bbbbbbb"))
	s.sources = sourcesOf(s.snapshots, regOf("team/web", "shop", "web-dev"))
	snap := s.snapshots.(fakeSnaps).snap
	snap.Deployments = []cluster.Deployment{{Summary: cluster.DeploymentSummary{Name: "web", Namespace: "shop"}}}
	snap.OTel = &cluster.OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "web-dev", Workload: "web"}}}
	at := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
	q := Query{ClusterID: "c1", Workload: "shop/deployment/web", From: at.Add(-time.Second), To: at.Add(time.Second), ReleaseOnly: true}
	got, err := s.Changes(context.Background(), q)
	if err != nil || got.Repo != "team/web" || got.Method != model.CodeByRelease || len(got.Releases) != 1 {
		t.Errorf("按工作负载：%+v %v", got, err)
	}
	if _, err := s.Changes(context.Background(), Query{ClusterID: "c1", Workload: "shop/pod/web-1", From: q.From, To: q.To}); !errors.Is(err, ErrInvalidQuery) {
		t.Errorf("工作负载只认 Deployment / StatefulSet / DaemonSet：%v", err)
	}
}

// 只看某次发布时原因要说对：认不出工作负载、这段时间没有发布记录，与标签里没有提交号是三回事
func TestChanges_ReleaseOnlyReasons(t *testing.T) {
	at := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
	s, _, _ := setup()
	s.snapshots = fakeSnaps{&cluster.ClusterSnapshot{}}
	got, _ := s.Changes(context.Background(), Query{ClusterID: "c1", Namespace: "shop", Service: "web", From: at.Add(-time.Second), To: at.Add(time.Second), ReleaseOnly: true})
	if got.Method != model.CodeNone || got.Reason != model.CodeNoWorkload {
		t.Errorf("认不出工作负载：%+v", got)
	}
	s, _, _ = setup()
	got, _ = s.Changes(context.Background(), Query{ClusterID: "c1", Namespace: "shop", Service: "web", From: at.Add(-time.Second), To: at.Add(time.Second), ReleaseOnly: true})
	if got.Method != model.CodeNone || got.Reason != model.CodeNoRelease {
		t.Errorf("这段时间没有发布记录：%+v", got)
	}
}
