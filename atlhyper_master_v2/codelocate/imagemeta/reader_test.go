package imagemeta

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeRegistry 假的 OCI 镜像仓库：按摘要给清单与配置（/v2/<仓库>/manifests/<摘要>、/v2/<仓库>/blobs/<摘要>）
type fakeRegistry struct {
	blobs    map[string]fakeBlob // 摘要 → 内容
	status   int                 // 非 0 时一律回这个状态码
	requests atomic.Int32
	server   *httptest.Server
	repoPath string
}

type fakeBlob struct {
	mediaType string
	body      []byte
}

func newFakeRegistry(t *testing.T) *fakeRegistry {
	t.Helper()
	f := &fakeRegistry{blobs: map[string]fakeBlob{}, repoPath: "example-org/checkout"}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		if f.status != 0 {
			w.WriteHeader(f.status)
			return
		}
		prefix := "/v2/" + f.repoPath + "/"
		rest, ok := strings.CutPrefix(r.URL.Path, prefix)
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, dgst, _ := strings.Cut(rest, "/")
		b, ok := f.blobs[dgst]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", b.mediaType)
		w.Header().Set("Docker-Content-Digest", dgst)
		_, _ = w.Write(b.body)
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeRegistry) add(mediaType string, v any) (digest string, size int) {
	body, _ := json.Marshal(v)
	sum := sha256.Sum256(body)
	digest = "sha256:" + hex.EncodeToString(sum[:])
	f.blobs[digest] = fakeBlob{mediaType: mediaType, body: body}
	return digest, len(body)
}

func (f *fakeRegistry) repository() string {
	return strings.TrimPrefix(f.server.URL, "http://") + "/" + f.repoPath
}

func desc(mediaType, digest string, size int, extra map[string]any) map[string]any {
	d := map[string]any{"mediaType": mediaType, "digest": digest, "size": size}
	for k, v := range extra {
		d[k] = v
	}
	return d
}

// manifestWithLabels 一个单架构清单 + 配置（配置带这些标签）；返回清单的摘要与大小
func (f *fakeRegistry) manifestWithLabels(mediaType string, labels map[string]string, annotations map[string]string) (string, int) {
	cfgDigest, cfgSize := f.add("application/vnd.oci.image.config.v1+json", map[string]any{"config": map[string]any{"Labels": labels}})
	m := map[string]any{"schemaVersion": 2, "mediaType": mediaType,
		"config": desc("application/vnd.oci.image.config.v1+json", cfgDigest, cfgSize, nil), "layers": []any{}}
	if annotations != nil {
		m["annotations"] = annotations
	}
	return f.add(mediaType, m)
}

func testReader(f *fakeRegistry) *OCIReader {
	r := NewOCIReader(5 * time.Second)
	r.PlainHTTP = true
	r.now = func() time.Time { return time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC) }
	return r
}

const ociIndex = "application/vnd.oci.image.index.v1+json"
const ociManifest = "application/vnd.oci.image.manifest.v1+json"

// 多架构：索引上只有 source、各平台的配置标签上有 revision（buildx 常见的样子）——按节点平台选清单，两样都认出、写明在哪读到的；
// 来源证明那一项不当成镜像；每个摘要只发几次请求
func TestOCIReader_IndexPicksNodePlatform(t *testing.T) {
	f := newFakeRegistry(t)
	const src = "https://github.com/example-org/example-repo"
	armDigest, armSize := f.manifestWithLabels(ociManifest, map[string]string{"org.opencontainers.image.source": src,
		"org.opencontainers.image.revision": "0123456789abcdef0123456789abcdef01234567"}, nil)
	amdDigest, amdSize := f.manifestWithLabels(ociManifest, map[string]string{}, nil)
	attDigest, attSize := f.manifestWithLabels(ociManifest, map[string]string{"org.opencontainers.image.revision": "ffffffff"}, nil)
	idxDigest, _ := f.add(ociIndex, map[string]any{"schemaVersion": 2, "mediaType": ociIndex,
		"annotations": map[string]string{"org.opencontainers.image.source": src},
		"manifests": []any{
			desc(ociManifest, amdDigest, amdSize, map[string]any{"platform": map[string]string{"os": "linux", "architecture": "amd64"}}),
			desc(ociManifest, armDigest, armSize, map[string]any{"platform": map[string]string{"os": "linux", "architecture": "arm64", "variant": "v8"}}),
			desc(ociManifest, attDigest, attSize, map[string]any{"platform": map[string]string{"os": "unknown", "architecture": "unknown"},
				"annotations": map[string]string{attestationRefType: "attestation-manifest"}}),
		}})
	r := testReader(f)
	got := r.FetchImageMeta(context.Background(), f.repository(), idxDigest, Platform{Architecture: "arm64"})
	if got.Status != StatusOK || got.Source != src || got.SourceFrom != FromIndex ||
		got.Revision != "0123456789abcdef0123456789abcdef01234567" || got.RevisionFrom != FromConfig || got.Platform != "linux/arm64" {
		t.Errorf("arm64 节点：%+v", got)
	}
	if n := f.requests.Load(); n > 4 {
		t.Errorf("一个摘要最多几次请求（索引、清单、配置），实际 %d 次", n)
	}
	amd := r.FetchImageMeta(context.Background(), f.repository(), idxDigest, Platform{Architecture: "amd64"})
	if amd.Status != StatusOK || amd.Source != src || amd.Revision != "" || amd.Platform != "linux/amd64" {
		t.Errorf("amd64 节点（配置上没有 revision）：%+v", amd)
	}
	none := r.FetchImageMeta(context.Background(), f.repository(), idxDigest, Platform{Architecture: "s390x"})
	if none.Status != StatusOK || none.Source != src || none.Revision != "" {
		t.Errorf("索引里没有这个平台：只记下索引上的：%+v", none)
	}
	if unknown := r.FetchImageMeta(context.Background(), f.repository(), idxDigest, Platform{}); unknown.Platform != UnknownPlatform || unknown.Revision != "" {
		t.Errorf("不知道节点平台时不选清单：%+v", unknown)
	}
}

// 单架构的 Docker 清单、标注只用 label-schema 旧名：照样认；清单上的标注排在配置之前；两样都没有时 no_annotation
func TestOCIReader_SingleManifestLegacyNames(t *testing.T) {
	f := newFakeRegistry(t)
	d, _ := f.manifestWithLabels("application/vnd.docker.distribution.manifest.v2+json",
		map[string]string{"org.label-schema.vcs-url": "https://github.com/example-org/legacy", "org.label-schema.vcs-ref": "abcdef1"},
		map[string]string{"org.opencontainers.image.revision": "1234567"})
	got := testReader(f).FetchImageMeta(context.Background(), f.repository(), d, Platform{Architecture: "amd64"})
	if got.Status != StatusOK || got.Source != "https://github.com/example-org/legacy" || got.SourceFrom != FromConfig ||
		got.Revision != "1234567" || got.RevisionFrom != FromManifest || got.Platform != "" {
		t.Errorf("单架构：%+v", got)
	}
	bare, _ := f.manifestWithLabels(ociManifest, map[string]string{"org.opencontainers.image.version": "24.04"}, nil)
	if got := testReader(f).FetchImageMeta(context.Background(), f.repository(), bare, Platform{}); got.Status != StatusNoAnnotation {
		t.Errorf("没有 source / revision：%+v", got)
	}
}

// 读失败分清：要凭据、没有这个摘要、其余（按退避重读）
func TestOCIReader_Failures(t *testing.T) {
	f := newFakeRegistry(t)
	const missing = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	if got := testReader(f).FetchImageMeta(context.Background(), f.repository(), missing, Platform{}); got.Status != StatusNotFound {
		t.Errorf("没有这个摘要：%+v", got)
	}
	f.status = http.StatusUnauthorized
	if got := testReader(f).FetchImageMeta(context.Background(), f.repository(), missing, Platform{}); got.Status != StatusUnauthorized {
		t.Errorf("要凭据：%+v", got)
	}
	f.status = http.StatusBadGateway
	if got := testReader(f).FetchImageMeta(context.Background(), f.repository(), missing, Platform{}); got.Status != StatusFailed {
		t.Errorf("镜像仓库出错：%+v", got)
	}
	// 内容与摘要对不上（被改过）：不认
	f.status = 0
	d, _ := f.manifestWithLabels(ociManifest, map[string]string{"org.opencontainers.image.source": "https://github.com/example-org/x"}, nil)
	b := f.blobs[d]
	b.body = append([]byte(nil), b.body...)
	b.body[len(b.body)-2] = ' '
	f.blobs[d] = b
	if got := testReader(f).FetchImageMeta(context.Background(), f.repository(), d, Platform{}); got.Status == StatusOK {
		t.Errorf("摘要对不上的内容不该认：%+v", got)
	}
}
