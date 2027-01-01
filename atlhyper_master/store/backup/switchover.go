package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 原来的库挪到数据目录里的这个目录（数据目录常常是卷的挂载点，自己改不了名）。
// 换库期间名字带 unfinishedSuffix，换完核对过才去掉：带着它就是换到一半，主控拒绝启动
const (
	previousPrefix   = "before-restore-"
	unfinishedSuffix = ".unfinished"
	previousRecord   = "restore.json"
	previousStamp    = "20060102T150405Z"
)

// previousNameAttempts 同一秒里还原两次时，名字后面加序号
const previousNameAttempts = 20

// switchRecord 换库之前先记下的：原来有哪些文件、换成哪一份备份。退回去时照它做
type switchRecord struct {
	StartedAt     string   `json:"startedAt"`
	BackupDir     string   `json:"backupDir"`
	BackupTakenAt string   `json:"backupTakenAt"`
	Files         []string `json:"files"` // 原来在的文件（主控的库与附属文件）
}

// switchover 一次换库：原来的文件挪进 previous，新的放到原位
type switchover struct {
	data     dataFiles
	previous string // 不带 unfinishedSuffix 的完整路径
	record   switchRecord
	rename   func(oldPath, newPath string) error
}

func (s *switchover) unfinished() string { return s.previous + unfinishedSuffix }

// beginSwitchover 建好放原来的库的目录，记下原来有哪些文件。到这里为止原来的库还没有动
func beginSwitchover(data dataFiles, record switchRecord, startedAt time.Time, rename func(string, string) error) (*switchover, error) {
	record.StartedAt = database.Stamp(startedAt)
	for _, name := range data.owned() {
		found, err := exists(filepath.Join(data.dir, name))
		if err != nil {
			return nil, err
		}
		if found {
			record.Files = append(record.Files, name)
		}
	}
	s := &switchover{data: data, record: record, rename: rename}
	if err := s.makePreviousDir(startedAt); err != nil {
		return nil, err
	}
	content, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return nil, err
	}
	err = writeFileSynced(filepath.Join(s.unfinished(), previousRecord), append(content, '\n'))
	if err == nil {
		err = errors.Join(syncPath(s.unfinished()), syncPath(data.dir))
	}
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(s.unfinished()))
	}
	return s, nil
}

func (s *switchover) makePreviousDir(startedAt time.Time) error {
	base := filepath.Join(s.data.dir, previousPrefix+startedAt.UTC().Format(previousStamp))
	for attempt := 1; attempt <= previousNameAttempts; attempt++ {
		s.previous = base
		if attempt > 1 {
			s.previous = fmt.Sprintf("%s-%d", base, attempt)
		}
		if taken, err := exists(s.previous); err != nil {
			return err
		} else if taken {
			continue
		}
		err := os.Mkdir(s.unfinished(), privateDir)
		if !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return fmt.Errorf("%s 开头的名字都用过了", base)
}

// run 把原来的文件全部挪走，再把 staged 里的放到原位；check 核对放好的库。
// 出错时不退回，由调用方调 undo
func (s *switchover) run(staged string, incoming []ManifestFile, check func() error) error {
	for _, name := range s.record.Files {
		if err := s.rename(filepath.Join(s.data.dir, name), filepath.Join(s.unfinished(), name)); err != nil {
			return failure("把原来的 "+name+" 挪到旁边", err)
		}
	}
	for _, file := range incoming {
		if err := s.rename(filepath.Join(staged, file.Name), s.data.path(file.Role)); err != nil {
			return failure("把还原的 "+file.Name+" 放到位", err)
		}
	}
	if err := errors.Join(syncPath(s.unfinished()), syncPath(s.data.dir)); err != nil {
		return failure("让换好的库落盘", err)
	}
	if err := check(); err != nil {
		return err
	}
	if err := s.rename(s.unfinished(), s.previous); err != nil {
		return failure("收尾", err)
	}
	return nil
}

// undo 退回换库之前的样子：挪走的放回原位，放上来的删掉。
// 做到一半再被打断也能重做：放回去的不在 previous 里了，但还在记录里，不会当成新放上来的删掉
func (s *switchover) undo() error {
	before := map[string]bool{}
	for _, name := range s.record.Files {
		before[name] = true
	}
	for _, name := range s.data.owned() {
		inPlace, aside := filepath.Join(s.data.dir, name), filepath.Join(s.unfinished(), name)
		movedAway, err := exists(aside)
		if err != nil {
			return err
		}
		if movedAway {
			if err := s.rename(aside, inPlace); err != nil { // 原位上若是新放上来的，直接被换掉
				return err
			}
			continue
		}
		if !before[name] {
			if err := os.Remove(inPlace); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	if err := syncPath(s.data.dir); err != nil {
		return err
	}
	return errors.Join(os.RemoveAll(s.unfinished()), syncPath(s.data.dir))
}

// UnfinishedRestore 主库所在的目录里有没有换到一半的还原；有时返回它的目录名。
// 主控启动时先看：这时原来的库可能已经挪走、新的还没放上来，直接打开会在原位建一个空库
func UnfinishedRestore(databasePath string) (string, error) {
	entries, err := os.ReadDir(filepath.Dir(databasePath))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() && strings.HasPrefix(name, previousPrefix) && strings.HasSuffix(name, unfinishedSuffix) {
			return name, nil
		}
	}
	return "", nil
}

// resumeSwitchover 接手上次换到一半的，用来退回去。
// 记录读不到 = 还没写完就被打断了，那时原来的文件一个都没动
func resumeSwitchover(data dataFiles, unfinishedName string, rename func(string, string) error) (*switchover, error) {
	s := &switchover{data: data, rename: rename,
		previous: filepath.Join(data.dir, strings.TrimSuffix(unfinishedName, unfinishedSuffix))}
	content, err := os.ReadFile(filepath.Join(s.unfinished(), previousRecord))
	if err == nil {
		err = json.Unmarshal(content, &s.record)
	}
	if err == nil {
		return s, nil
	}
	for _, name := range data.owned() {
		movedAway, existsErr := exists(filepath.Join(s.unfinished(), name))
		if existsErr != nil {
			return nil, existsErr
		}
		if movedAway {
			return nil, fmt.Errorf("%s 里的 %s 读不出来，而原来的库已经挪了进去: %w", s.unfinished(), previousRecord, err)
		}
		found, existsErr := exists(filepath.Join(data.dir, name))
		if existsErr != nil {
			return nil, existsErr
		}
		if found {
			s.record.Files = append(s.record.Files, name) // 都是原来的，退回时不能删
		}
	}
	return s, nil
}
