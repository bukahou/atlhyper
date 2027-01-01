package database

import (
	"os"
	"path/filepath"
	"testing"
)

// 容器层、内存文件系统上的库：启动日志要说「数据不会留下」；普通磁盘或卷、判断不了的不说
func TestStorageLocation_LoseDataNote(t *testing.T) {
	cases := []struct {
		name     string
		fsType   int64
		wantKind StorageKind
		wantNote bool
	}{
		{"overlay", fsMagicOverlay, StorageContainerLayer, true},
		{"aufs", fsMagicAufs, StorageContainerLayer, true},
		{"tmpfs", fsMagicTmpfs, StorageMemory, true},
		{"ext4", 0xEF53, StorageOrdinary, false},
	}
	for _, c := range cases {
		kind := storageKindOf(c.fsType)
		note := StorageLocation{Kind: kind}.LoseDataNote()
		if kind != c.wantKind || (note != "") != c.wantNote {
			t.Errorf("%s：kind=%d note=%q，want kind=%d 有说明=%v", c.name, kind, note, c.wantKind, c.wantNote)
		}
	}
	if note := (StorageLocation{Kind: StorageUnknown}).LoseDataNote(); note != "" {
		t.Errorf("判断不了时不该说数据会丢：%q", note)
	}
}

// 打开前记下新建还是沿用；路径写成绝对路径；目录在时读得到文件系统
func TestStorageLocation_BeforeAndAfterOpen(t *testing.T) {
	t.Chdir(t.TempDir())
	fresh := storageLocationBeforeOpen("data/master.db")
	if fresh.Existed || !filepath.IsAbs(fresh.Path) {
		t.Fatalf("新库：%+v", fresh)
	}
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("data/master.db", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if existing := storageLocationBeforeOpen("data/master.db"); !existing.Existed {
		t.Errorf("已有库应记为沿用：%+v", existing)
	}
	located := fresh.withFilesystem()
	if located.Kind == StorageUnknown && filesystemTypeSupported {
		t.Errorf("Linux 上应读得到文件系统：%+v", located)
	}
}
