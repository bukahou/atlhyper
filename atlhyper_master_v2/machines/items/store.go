// Package items 外面的机器上看着的东西（一个脚本、一个容器）各自的记录：整份留在内存里，改了的隔一阵写库，重启之后接着。
// 记什么由用它的包定（T），这里只管认、存、让它不提醒。
package items

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

var log = logger.Module("MachineItems")

// Ref 哪台机器上的哪一样
type Ref = database.MachineItemRef

// maxPerMachine 一台机器最多记多少样：机器送来多少个名字都不能把内存、库撑大
const maxPerMachine = 400

// Entry 一样东西现在的记录
type Entry[T any] struct {
	Ref
	Quiet  bool      // 有人让它不提醒
	SeenAt time.Time // 最近一次看到它（主控的时钟）
	State  T
}

// Store 一类东西（几种 Kind）的记录
type Store[T any] struct {
	repo  database.MachineItemRepository
	kinds []string

	mu      sync.RWMutex
	entries map[Ref]*Entry[T]
	perHost map[string]int
	unsaved map[Ref]bool
}

// NewStore kinds 是归它管的几种
func NewStore[T any](repo database.MachineItemRepository, kinds ...string) *Store[T] {
	return &Store[T]{repo: repo, kinds: kinds, entries: map[Ref]*Entry[T]{}, perHost: map[string]int{}, unsaved: map[Ref]bool{}}
}

// Load 启动时读回。单独一样读不懂的丢掉、从头记，不拖着启动
func (s *Store[T]) Load(ctx context.Context) error {
	rows, err := s.repo.ListLive(ctx, s.kinds...)
	if err != nil {
		return fmt.Errorf("读机器上看着的东西: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, row := range rows {
		e := &Entry[T]{Ref: row.MachineItemRef, Quiet: row.Quiet, SeenAt: row.SeenAt}
		if err := json.Unmarshal([]byte(row.State), &e.State); err != nil {
			log.Warn("机器上一样东西的记录读不懂，从头记", "machine", row.MachineID, "kind", row.Kind, "err", err)
			var empty T
			e.State = empty
		}
		s.entries[e.Ref] = e
		s.perHost[e.MachineID]++
	}
	return nil
}

// Update 改（没有就加）一样；change 说改没改，改了的才写库。State 里的切片要换新的，⛔ 不在原处改：别处拿着旧的在读
func (s *Store[T]) Update(ref Ref, change func(e *Entry[T]) (changed bool)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.entries[ref]
	if e == nil {
		if s.perHost[ref.MachineID] >= maxPerMachine {
			return
		}
		e = &Entry[T]{Ref: ref}
		s.entries[ref] = e
		s.perHost[ref.MachineID]++
	}
	if change(e) {
		s.unsaved[ref] = true
	}
}

// Of 一台机器上的，按种类、名字排
func (s *Store[T]) Of(machineID string) []Entry[T] {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Entry[T]
	for ref, e := range s.entries {
		if ref.MachineID == machineID {
			out = append(out, *e)
		}
	}
	slices.SortFunc(out, func(a, b Entry[T]) int {
		return cmp.Or(strings.Compare(a.Kind, b.Kind), strings.Compare(a.Name, b.Name), strings.Compare(a.Owner, b.Owner))
	})
	return out
}

// SetQuiet 让一样不提醒，或重新提醒；没有这一样时返回 database.ErrMachineItemNotFound
func (s *Store[T]) SetQuiet(ctx context.Context, ref Ref, quiet bool) error {
	s.mu.RLock()
	known := s.entries[ref] != nil
	s.mu.RUnlock()
	if !known {
		return database.ErrMachineItemNotFound
	}
	err := s.repo.SetQuiet(ctx, ref, quiet)
	if errors.Is(err, database.ErrMachineItemNotFound) { // 刚看到，还没写过库
		if err = s.save(ctx, []Ref{ref}); err == nil {
			err = s.repo.SetQuiet(ctx, ref, quiet)
		}
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.entries[ref]; e != nil {
		e.Quiet = quiet
	}
	return nil
}

// Save 改了的写库；写不进去的下一次再写
func (s *Store[T]) Save(ctx context.Context) {
	s.mu.Lock()
	refs := make([]Ref, 0, len(s.unsaved))
	for ref := range s.unsaved {
		refs = append(refs, ref)
	}
	clear(s.unsaved)
	s.mu.Unlock()
	if len(refs) == 0 {
		return
	}
	if err := s.save(ctx, refs); err != nil {
		log.Warn("没写下机器上的东西，稍后再写", "count", len(refs), "err", err)
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, ref := range refs {
			if s.entries[ref] != nil {
				s.unsaved[ref] = true
			}
		}
	}
}

func (s *Store[T]) save(ctx context.Context, refs []Ref) error {
	s.mu.RLock()
	rows := make([]*database.MachineItem, 0, len(refs))
	for _, ref := range refs {
		e := s.entries[ref]
		if e == nil {
			continue
		}
		state, err := json.Marshal(e.State)
		if err != nil {
			s.mu.RUnlock()
			return err
		}
		rows = append(rows, &database.MachineItem{MachineItemRef: ref, SeenAt: e.SeenAt, State: string(state)})
	}
	s.mu.RUnlock()
	return s.repo.Save(ctx, rows)
}

// ForgetMachine 吊销了的机器：内存里的不留。库里的行跟着机器那一行留着，读回时不给
func (s *Store[T]) ForgetMachine(machineID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ref := range s.entries {
		if ref.MachineID == machineID {
			s.drop(ref)
		}
	}
}

// Sweep 拿掉 gone 说不要了的
func (s *Store[T]) Sweep(ctx context.Context, gone func(e Entry[T]) bool) {
	s.mu.RLock()
	var refs []Ref
	for ref, e := range s.entries {
		if gone(*e) {
			refs = append(refs, ref)
		}
	}
	s.mu.RUnlock()
	if len(refs) == 0 {
		return
	}
	if err := s.repo.Delete(ctx, refs); err != nil {
		log.Warn("没删掉机器上已经没有了的东西，稍后再删", "count", len(refs), "err", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ref := range refs {
		s.drop(ref)
	}
}

func (s *Store[T]) drop(ref Ref) {
	if s.entries[ref] == nil {
		return
	}
	delete(s.entries, ref)
	delete(s.unsaved, ref)
	if s.perHost[ref.MachineID]--; s.perHost[ref.MachineID] <= 0 {
		delete(s.perHost, ref.MachineID)
	}
}
