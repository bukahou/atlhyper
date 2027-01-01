// Package profiles 按需剖析（S3）：哪些 Pod 能抓、下发抓取、解析成树与「占得最多的」、存 30 天。
//
// 抓取经 Agent：Agent 只连指令里那个 Pod 自己的地址与名为 pprof 的容器端口；这里先按快照核对
// Pod 属于这个服务且有剖析端口，再下发（两边各自守门，G9）。
package profiles

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// Retention 剖析结果保留多久
const Retention = 30 * 24 * time.Hour

// listLimit 一个服务的列表最多列多少次
const listLimit = 50

// maxEnvLen 环境名的上限（与告警条件、Agent 指令的环境上限一致）
const maxEnvLen = 128

// captureMargin 等 Agent 回结果的时间 = 抓取秒数 + Agent 连 Pod 的余量 + 回传的余量
const captureMargin = 20 * time.Second

// CommandRunner 下发指令并等结果（operations.CommandService 满足）
type CommandRunner interface {
	ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error)
}

// SnapshotReader 集群快照
type SnapshotReader interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// Profiles 网关用的入口
// env 是服务的环境：nil = 不分环境（与加环境之前一样）
type Profiles interface {
	Targets(ctx context.Context, clusterID, namespace, service string, env *string) (*model.ProfileTargets, error)
	Capture(ctx context.Context, req model.ProfileCaptureRequest, actor string, userID int64) (*model.Profile, error)
	List(ctx context.Context, clusterID, namespace, service string, env *string) (*model.ProfileList, error)
	Get(ctx context.Context, id string) (*model.Profile, error)
}

// Service 剖析服务
type Service struct {
	repo     database.ProfileRepository
	commands CommandRunner
	snaps    SnapshotReader
	cls      Classifier
	now      func() time.Time
}

// NewProfileService 创建剖析服务
func NewProfileService(repo database.ProfileRepository, commands CommandRunner, snaps SnapshotReader, cls Classifier) *Service {
	return &Service{repo: repo, commands: commands, snaps: snaps, cls: cls, now: time.Now}
}

var _ Profiles = (*Service)(nil)

// Targets 一个服务的 Pod（按服务名对应规则 serviceresolve.Resolver.ResolveServiceEnv 认）里，容器上有名为 pprof 的端口的
func (s *Service) Targets(_ context.Context, clusterID, namespace, service string, env *string) (*model.ProfileTargets, error) {
	snap, err := s.snaps.GetSnapshot(clusterID)
	if err != nil {
		return nil, err
	}
	out, _ := targetsOf(snap, namespace, service, env)
	return out, nil
}

// targetsOf 见 Targets；另给 Pod 所在的 K8s 命名空间（服务的命名空间可以与它不同，抓取指令按它下发）
func targetsOf(snap *cluster.ClusterSnapshot, namespace, service string, env *string) (*model.ProfileTargets, string) {
	out := &model.ProfileTargets{Pods: []model.ProfileTargetPod{}, Kinds: command.ProfileKinds, CPUSeconds: command.ProfileCPUSeconds, PortName: command.ProfilePortName}
	var pods []*cluster.Pod
	k8sNs := namespace
	if snap != nil {
		t := serviceresolve.Of(snap).ResolveServiceEnv(namespace, service, env) // 与服务列表、运行时同一个规则
		pods = t.Pods
		if t.K8sNamespace != "" {
			k8sNs = t.K8sNamespace
		}
	}
	if len(pods) == 0 {
		out.Reason = "no_pods"
		return out, k8sNs
	}
	for _, p := range pods {
		if hasProfilePort(p) {
			out.Pods = append(out.Pods, model.ProfileTargetPod{Name: p.Summary.Name, Ready: p.Status.Phase == "Running"})
		}
	}
	if len(out.Pods) == 0 {
		out.Reason = "no_pprof_port"
		return out, k8sNs
	}
	sort.Slice(out.Pods, func(i, j int) bool { return out.Pods[i].Name < out.Pods[j].Name })
	out.Instrumented = true
	return out, k8sNs
}

// envOfCapture 存下的环境：请求带了就用它；没带时这个服务在快照的服务清单里只有一个环境就是它，否则不知道（nil）
func envOfCapture(snap *cluster.ClusterSnapshot, namespace, service string, env *string) *string {
	if env != nil || snap == nil {
		return env
	}
	if envs := aiops.ServiceKeyIndexOf(snap.OTel).Envs(namespace, service); len(envs) == 1 {
		e := envs[0]
		return &e
	}
	return nil
}

func hasProfilePort(p *cluster.Pod) bool {
	for _, c := range p.Containers {
		for _, port := range c.Ports {
			if port.Name == command.ProfilePortName && port.ContainerPort > 0 {
				return true
			}
		}
	}
	return false
}

// Capture 抓一次：核对 Pod 能抓 → 经 Agent 取回 → 解析 → 存下
func (s *Service) Capture(ctx context.Context, req model.ProfileCaptureRequest, actor string, userID int64) (*model.Profile, error) {
	return s.CaptureFor(ctx, req, model.ProfileCaptureBy{Requester: actor, UserID: userID})
}

// ByRequester 某个要求者（如 plan:<方案编号>）最近一次的剖析（带「占得最多的」、不带树）；没有（没抓到或过了保留期已删）时为 nil
func (s *Service) ByRequester(ctx context.Context, requestedBy string) (*model.Profile, error) {
	row, err := s.repo.GetByRequester(ctx, requestedBy)
	if err != nil || row == nil {
		return nil, err
	}
	return toSummary(row)
}

// CaptureFor 替谁抓一次（与 Capture 同一套核对与守门）：方案批准后用，指令编号与历史来源由方案给
func (s *Service) CaptureFor(ctx context.Context, req model.ProfileCaptureRequest, by model.ProfileCaptureBy) (*model.Profile, error) {
	params := command.CaptureProfileParams{Kind: req.Kind, Seconds: req.Seconds}
	if err := params.Validate(); err != nil {
		return nil, fmt.Errorf("%w：%v", model.ErrProfileInvalid, err)
	}
	if req.ClusterID == "" || req.Namespace == "" || req.Service == "" || req.Pod == "" {
		return nil, fmt.Errorf("%w：集群、命名空间、服务、Pod 都要给", model.ErrProfileInvalid)
	}
	if req.Environment != nil && len(*req.Environment) > maxEnvLen {
		return nil, fmt.Errorf("%w：环境名太长", model.ErrProfileInvalid)
	}
	snap, err := s.snaps.GetSnapshot(req.ClusterID)
	if err != nil {
		return nil, err
	}
	targets, k8sNs := targetsOf(snap, req.Namespace, req.Service, req.Environment)
	if !slices.ContainsFunc(targets.Pods, func(p model.ProfileTargetPod) bool { return p.Name == req.Pod }) {
		return nil, model.ErrProfileTarget
	}
	res, err := s.commands.ExecuteCommandSync(ctx, &model.CreateCommandRequest{
		ClusterID: req.ClusterID, Action: command.ActionCaptureProfile, TargetKind: "Pod",
		TargetNamespace: k8sNs, TargetName: req.Pod, Params: params.ToParams(),
		Source: command.SourceWeb, UserID: by.UserID, CommandID: by.CommandID, Issuer: by.Issuer, HistorySource: by.HistorySource,
	}, time.Duration(req.Seconds)*time.Second+captureMargin)
	if err != nil {
		return nil, fmt.Errorf("%w：%v", model.ErrProfileUnreached, err)
	}
	if !res.Success {
		return nil, fmt.Errorf("%w：%s", model.ErrProfileUnreached, res.Code)
	}
	raw, err := base64.StdEncoding.DecodeString(res.Output)
	if err != nil {
		return nil, fmt.Errorf("Station 交回的剖析文件: %w", err)
	}
	parsed, err := Parse(raw, req.Kind, s.cls)
	if err != nil {
		return nil, err
	}
	id, err := newProfileID()
	if err != nil {
		return nil, err
	}
	stored := storedTop{Top: parsed.Top, Note: parsed.Note, Total: parsed.Total}
	topJSON, err := json.Marshal(stored)
	if err != nil {
		return nil, err
	}
	row := &database.Profile{
		ID: id, ClusterID: req.ClusterID, Namespace: req.Namespace, Service: req.Service, Env: envOfCapture(snap, req.Namespace, req.Service, req.Environment), Pod: req.Pod,
		Kind: req.Kind, Seconds: req.Seconds, RequestedBy: by.Requester, CapturedAt: s.now().UTC(),
		TreeGz: parsed.TreeGz, TopJSON: string(topJSON), SizeBytes: len(parsed.TreeGz),
	}
	if err := s.repo.Create(ctx, row); err != nil {
		return nil, fmt.Errorf("保存剖析结果: %w", err)
	}
	return toProfile(row)
}

// List 一个服务的剖析，新的在前（不带树）；env 给了时只列这个环境的与不知道环境的（加环境之前抓的）
func (s *Service) List(ctx context.Context, clusterID, namespace, service string, env *string) (*model.ProfileList, error) {
	rows, err := s.repo.ListByService(ctx, clusterID, namespace, service, env, listLimit)
	if err != nil {
		return nil, err
	}
	out := &model.ProfileList{Items: make([]model.ProfileSummary, 0, len(rows))}
	for _, r := range rows {
		sum, err := toSummary(r)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, sum.ProfileSummary)
	}
	return out, nil
}

// Get 一次剖析的全部内容
func (s *Service) Get(ctx context.Context, id string) (*model.Profile, error) {
	row, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, model.ErrProfileNotFound
	}
	return toProfile(row)
}

// storedTop top_json 列的形态：「占得最多的」、结论与总量
type storedTop struct {
	Top   []model.ProfileTopItem `json:"top"`
	Note  *model.ProfileNote     `json:"note"`
	Total model.ProfileTotal     `json:"total"`
}

func toSummary(r *database.Profile) (*model.Profile, error) {
	var st storedTop
	if err := json.Unmarshal([]byte(r.TopJSON), &st); err != nil {
		return nil, fmt.Errorf("剖析 %s 的 top_json: %w", r.ID, err)
	}
	if st.Top == nil {
		st.Top = []model.ProfileTopItem{}
	}
	return &model.Profile{
		ProfileSummary: model.ProfileSummary{
			ID: r.ID, Kind: r.Kind, Environment: r.Env, Pod: r.Pod, Seconds: r.Seconds, CapturedAt: r.CapturedAt.UTC().Format(time.RFC3339),
			RequestedBy: requesterOf(r.RequestedBy), Total: st.Total, Note: st.Note, SizeBytes: r.SizeBytes,
		},
		Namespace: r.Namespace, Service: r.Service, Top: st.Top,
		Tree: model.ProfileNode{Children: []model.ProfileNode{}},
	}, nil
}

func toProfile(r *database.Profile) (*model.Profile, error) {
	p, err := toSummary(r)
	if err != nil {
		return nil, err
	}
	if len(r.TreeGz) > 0 {
		tree, err := treeFromGz(r.TreeGz)
		if err != nil {
			return nil, fmt.Errorf("剖析 %s 的树: %w", r.ID, err)
		}
		p.Tree = tree
	}
	return p, nil
}

// requesterOf requested_by 列：用户名，或 plan:<方案编号>
func requesterOf(s string) model.ProfileRequester {
	if id, ok := strings.CutPrefix(s, "plan:"); ok {
		return model.ProfileRequester{Kind: "plan", PlanID: id}
	}
	return model.ProfileRequester{Kind: "user", Name: s}
}

func newProfileID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成剖析编号: %w", err)
	}
	return "prof-" + hex.EncodeToString(b), nil
}

// IsTargetError 网关按它给 400 / 404（类型判断，不看文字）
func IsTargetError(err error) bool {
	return errors.Is(err, model.ErrProfileTarget) || errors.Is(err, model.ErrProfileInvalid)
}
