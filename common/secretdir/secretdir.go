// Package secretdir 读挂进容器里的 K8s Secret：一项一个文件，文件名就是键
package secretdir

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Read 每一项的键与值。dir 为空、目录不存在时 mounted 为假：清单里没有挂；挂了、还没有建 Secret 的是空目录。
// ⛔ 报错只带文件名，不带内容
func Read(dir string) (values map[string]string, mounted bool, err error) {
	if dir == "" {
		return nil, false, nil
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	values = map[string]string{}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "..") { // K8s 换内容用的 ..data 与带时刻的目录
			continue
		}
		content, readErr := os.ReadFile(filepath.Join(dir, entry.Name()))
		if readErr != nil {
			err = errors.Join(err, readErr)
			continue
		}
		values[entry.Name()] = string(content)
	}
	return values, true, err
}
