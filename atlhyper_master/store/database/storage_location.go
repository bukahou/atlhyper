package database

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// StorageKind 库所在目录的文件系统能不能留住数据
type StorageKind int

const (
	// StorageUnknown 判断不了（不是 Linux，或读不到文件系统信息）
	StorageUnknown StorageKind = iota
	// StorageOrdinary 普通磁盘或挂进来的卷
	StorageOrdinary
	// StorageContainerLayer 容器自己的文件层（overlay / aufs）：没有挂卷，换容器后数据不会留下
	StorageContainerLayer
	// StorageMemory 内存文件系统（tmpfs）：重启后数据不会留下
	StorageMemory
)

// 文件系统类型号（statfs 的 f_type，见 Linux include/uapi/linux/magic.h）
const (
	fsMagicOverlay = 0x794c7630
	fsMagicAufs    = 0x61756673
	fsMagicTmpfs   = 0x01021994
)

// storageKindOf 按文件系统类型号归类
func storageKindOf(fsType int64) StorageKind {
	switch fsType {
	case fsMagicOverlay, fsMagicAufs:
		return StorageContainerLayer
	case fsMagicTmpfs:
		return StorageMemory
	default:
		return StorageOrdinary
	}
}

// StorageLocation 库文件在哪、是新建还是沿用、所在目录能不能留住数据（写进启动日志）
type StorageLocation struct {
	Path    string // 绝对路径
	Existed bool   // 打开之前库文件已经在了
	Kind    StorageKind
	FSType  int64 // 文件系统类型号；Kind 为 StorageUnknown 时为 0
}

// LoseDataNote 数据不会留下时给运维的说明；留得住或判断不了时为空
func (l StorageLocation) LoseDataNote() string {
	switch l.Kind {
	case StorageContainerLayer:
		return "库所在目录没有挂卷，在容器自己的文件层上：换容器后数据不会留下。把持久卷挂到这个目录，或用 MASTER_DB_PATH 指向挂了卷的目录"
	case StorageMemory:
		return "库所在目录在内存文件系统（tmpfs）上：重启后数据不会留下。把持久卷挂到这个目录，或用 MASTER_DB_PATH 指向挂了卷的目录"
	}
	return ""
}

// storageLocationBeforeOpen 打开前记下库文件在不在（打开会新建）
func storageLocationBeforeOpen(path string) StorageLocation {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	_, statErr := os.Stat(abs)
	return StorageLocation{Path: abs, Existed: !errors.Is(statErr, fs.ErrNotExist)}
}

// withFilesystem 补上所在目录的文件系统（目录在打开后才一定存在）
func (l StorageLocation) withFilesystem() StorageLocation {
	fsType, ok := filesystemType(filepath.Dir(l.Path))
	if !ok {
		l.Kind, l.FSType = StorageUnknown, 0
		return l
	}
	l.Kind, l.FSType = storageKindOf(fsType), fsType
	return l
}

// DirectoryStorage 目录（须已存在）所在的文件系统能不能留住数据
func DirectoryStorage(dir string) StorageKind {
	fsType, ok := filesystemType(dir)
	if !ok {
		return StorageUnknown
	}
	return storageKindOf(fsType)
}
