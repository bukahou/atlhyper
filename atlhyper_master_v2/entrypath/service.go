package entrypath

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"k8s.io/apimachinery/pkg/util/validation"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
)

var log = logger.Module("EntryPath")

// Service 入口路径：声明的清单存库，自动推的那一段每次从最新快照算
type Service struct {
	repo      database.EntryComponentRepository
	snapshots SnapshotReader
	clusters  ClusterLookup
	now       func() time.Time
}

// NewEntryPathService 创建入口路径服务
func NewEntryPathService(repo database.EntryComponentRepository, snapshots SnapshotReader, clusters ClusterLookup) *Service {
	return &Service{repo: repo, snapshots: snapshots, clusters: clusters, now: time.Now}
}

var (
	_ EntryPaths    = (*Service)(nil)
	_ IncidentPaths = (*Service)(nil)
)

// snapshotOf 集群最新的快照；没有为 nil
func (s *Service) snapshotOf(clusterID string) *cluster.ClusterSnapshot {
	if s.snapshots == nil {
		return nil
	}
	snap, err := s.snapshots.GetSnapshot(clusterID)
	if err != nil {
		return nil
	}
	return snap
}

// known 登记过、或正在上报（有快照）的集群
func (s *Service) known(ctx context.Context, clusterID string) error {
	if clusterID == "" {
		return database.ErrClusterNotFound
	}
	if s.snapshotOf(clusterID) != nil {
		return nil
	}
	c, err := s.clusters.GetByID(ctx, clusterID)
	if err != nil {
		return fmt.Errorf("读集群登记: %w", err)
	}
	if c == nil {
		return database.ErrClusterNotFound
	}
	return nil
}

// declared 这个集群声明的清单
func (s *Service) declared(ctx context.Context, clusterID string) ([]model.EntryComponentView, error) {
	rows, err := s.repo.List(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	out := make([]model.EntryComponentView, 0, len(rows))
	for _, r := range rows {
		out = append(out, viewOf(r))
	}
	return out, nil
}

func viewOf(r *database.EntryComponent) model.EntryComponentView {
	return model.EntryComponentView{ID: r.ID, Namespace: r.Namespace, Kind: r.Kind, Name: r.Name, Note: r.Note,
		CreatedBy: r.CreatedBy, CreatedAt: database.Stamp(r.CreatedAt)}
}

// View 见 EntryPaths
func (s *Service) View(ctx context.Context, clusterID string) (*model.EntryPathView, error) {
	if err := s.known(ctx, clusterID); err != nil {
		return nil, err
	}
	declared, err := s.declared(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读入口路径的声明: %w", err)
	}
	snap := s.snapshotOf(clusterID)
	return &model.EntryPathView{
		ClusterID:  clusterID,
		Derived:    Derive(snap),
		Declared:   declared,
		Candidates: candidatesOf(snap, declared),
		Options: model.EntryPathOptions{
			Kinds: slices.Clone(model.EntryComponentKinds), MaxItems: model.EntryComponentMax, NoteMaxLength: model.EntryComponentNoteMax,
		},
	}, nil
}

// Declare 见 EntryPaths：字段去掉首尾空白后校验；工作负载不要求此刻在快照里（集群离线时也能填）
func (s *Service) Declare(ctx context.Context, clusterID string, in model.EntryComponentInput, actor string) (*model.EntryComponentView, error) {
	row, err := validateInput(in)
	if err != nil {
		return nil, err
	}
	if err := s.known(ctx, clusterID); err != nil {
		return nil, err
	}
	row.ClusterID, row.CreatedBy, row.CreatedAt = clusterID, actor, s.now()
	id, err := s.repo.Create(ctx, row, model.EntryComponentMax)
	switch {
	case errors.Is(err, database.ErrEntryComponentExists):
		return nil, &InputProblem{Field: "name", Problem: ProblemDuplicate}
	case errors.Is(err, database.ErrEntryComponentLimit):
		return nil, &InputProblem{Field: "items", Problem: ProblemLimit, Params: map[string]any{"max": model.EntryComponentMax}}
	case err != nil:
		return nil, fmt.Errorf("保存入口路径的声明: %w", err)
	}
	row.ID = id
	v := viewOf(row)
	log.Info("声明了入口路径上的组件", "cluster", clusterID, "namespace", v.Namespace, "kind", v.Kind, "name", v.Name, logger.KeyActor, actor)
	return &v, nil
}

// Remove 见 EntryPaths：没有这一项为 model.ErrEntryComponentNotFound
func (s *Service) Remove(ctx context.Context, clusterID string, id int64) error {
	ok, err := s.repo.Delete(ctx, clusterID, id)
	if err != nil {
		return fmt.Errorf("删除入口路径的声明: %w", err)
	}
	if !ok {
		return model.ErrEntryComponentNotFound
	}
	log.Info("删除了入口路径上的组件", "cluster", clusterID, "id", id)
	return nil
}

// validateInput 种类在允许名单里（大小写照 K8s 的写法）、命名空间是 DNS-1123 label、名字是 DNS-1123 subdomain、说明不超长
func validateInput(in model.EntryComponentInput) (*database.EntryComponent, error) {
	trim := func(p *string) string {
		if p == nil {
			return ""
		}
		return strings.TrimSpace(*p)
	}
	ns, kind, name, note := trim(in.Namespace), trim(in.Kind), trim(in.Name), strings.TrimSpace(in.Note)
	for _, f := range []struct{ field, value string }{{"namespace", ns}, {"kind", kind}, {"name", name}} {
		if f.value == "" {
			return nil, &InputProblem{Field: f.field, Problem: ProblemRequired}
		}
	}
	if !slices.Contains(model.EntryComponentKinds, kind) {
		return nil, &InputProblem{Field: "kind", Problem: ProblemNotAllowed, Params: map[string]any{"allowed": model.EntryComponentKinds}}
	}
	if len(validation.IsDNS1123Label(ns)) > 0 {
		return nil, &InputProblem{Field: "namespace", Problem: ProblemFormat}
	}
	if len(validation.IsDNS1123Subdomain(name)) > 0 {
		return nil, &InputProblem{Field: "name", Problem: ProblemFormat}
	}
	if utf8.RuneCountInString(note) > model.EntryComponentNoteMax {
		return nil, &InputProblem{Field: "note", Problem: ProblemTooLong, Params: map[string]any{"max": model.EntryComponentNoteMax}}
	}
	return &database.EntryComponent{Namespace: ns, Kind: kind, Name: name, Note: note}, nil
}
