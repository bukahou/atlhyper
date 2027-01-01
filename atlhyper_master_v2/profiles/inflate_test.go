package profiles

import (
	"bytes"
	"compress/gzip"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

func gz(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// 解压后超过上限的直接拒绝，不把整份解出来（压缩 100 倍以上的文件几十 KB 就能撑爆内存）
func TestParse_RejectsOversizedAfterInflate(t *testing.T) {
	bomb := gz(t, make([]byte, maxInflatedProfileBytes+1))
	if _, err := Parse(bomb, "cpu", testClassifier); !errors.Is(err, model.ErrProfileInvalid) {
		t.Fatalf("应拒绝：%v", err)
	}
}

// 解开一层还是 gzip：解析库会再解一层且没有上限，一律拒绝
func TestParse_RejectsNestedGzip(t *testing.T) {
	nested := gz(t, gz(t, []byte("x")))
	if _, err := Parse(nested, "cpu", testClassifier); !errors.Is(err, model.ErrProfileInvalid) {
		t.Fatalf("应拒绝：%v", err)
	}
}
