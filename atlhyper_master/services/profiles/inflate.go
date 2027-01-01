package profiles

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"

	"AtlHyper/atlhyper_master/shared/model"
)

// maxInflatedProfileBytes 解压后的上限。Agent 只限了压缩后的 8 MiB；压缩比极高的文件解开能到几个 GiB，
// 解析库对 gzip 是整份读进内存的，所以由这里先限量解开，再交给解析库
const maxInflatedProfileBytes = 64 << 20

var gzipMagic = []byte{0x1f, 0x8b}

// inflateProfile gzip 的先限量解开；解开后仍是 gzip 的拒绝（解析库会再解一层，且没有上限）
func inflateProfile(raw []byte) ([]byte, error) {
	if !bytes.HasPrefix(raw, gzipMagic) {
		return raw, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w：gzip 头不对：%v", model.ErrProfileInvalid, err)
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, maxInflatedProfileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w：解压失败：%v", model.ErrProfileInvalid, err)
	}
	if len(out) > maxInflatedProfileBytes {
		return nil, fmt.Errorf("%w：解压后超过 %d 字节", model.ErrProfileInvalid, maxInflatedProfileBytes)
	}
	if bytes.HasPrefix(out, gzipMagic) {
		return nil, fmt.Errorf("%w：解压后仍是 gzip", model.ErrProfileInvalid)
	}
	return out, nil
}
