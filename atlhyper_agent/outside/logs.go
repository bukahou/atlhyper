package outside

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"AtlHyper/model_v3/machine"
)

// lookAtJournal 系统日志读不读得了：真的读一条试试
func lookAtJournal(ctx context.Context) machine.ReadState {
	if _, err := exec.LookPath("journalctl"); err != nil {
		return machine.ReadMissing
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if exec.CommandContext(ctx, "journalctl", "--quiet", "--lines=1").Run() != nil {
		return machine.ReadDenied
	}
	return machine.ReadOK
}

// lookAtFile 一条路径（可以带 *）说的那些文件：一个都没有，还是有读不了的
func lookAtFile(pattern string) machine.ReadState {
	found, denied := expand("/", strings.Split(strings.TrimPrefix(pattern, "/"), "/"))
	readable := 0
	for _, file := range found {
		f, err := os.Open(file)
		if err != nil {
			denied = denied || errors.Is(err, fs.ErrPermission)
			continue
		}
		if info, err := f.Stat(); err == nil && !info.IsDir() {
			readable++
		}
		_ = f.Close()
	}
	switch {
	case denied:
		return machine.ReadDenied
	case readable == 0:
		return machine.ReadMissing
	default:
		return machine.ReadOK
	}
}

// expand 一层一层地找。filepath.Glob 碰到进不去的目录什么都不说，这里要说得出是没有还是不让看
func expand(dir string, rest []string) (found []string, denied bool) {
	name := rest[0]
	if !strings.ContainsAny(name, `*?[\`) {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err != nil {
			return nil, errors.Is(err, fs.ErrPermission)
		}
		if len(rest) == 1 {
			return []string{path}, false
		}
		return expand(path, rest[1:])
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, errors.Is(err, fs.ErrPermission)
	}
	for _, entry := range entries {
		if ok, _ := filepath.Match(name, entry.Name()); !ok {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if len(rest) == 1 {
			found = append(found, path)
			continue
		}
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			continue
		}
		more, no := expand(path, rest[1:])
		found, denied = append(found, more...), denied || no
	}
	return found, denied
}
