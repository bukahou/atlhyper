package imagemeta

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2/content"
	"oras.land/oras-go/v2/errdef"
	"oras.land/oras-go/v2/registry/remote"
	"oras.land/oras-go/v2/registry/remote/auth"
	"oras.land/oras-go/v2/registry/remote/errcode"
)

const (
	// maxManifestBytes 清单（索引）的大小上限；maxConfigBytes 配置的大小上限
	maxManifestBytes = 4 << 20
	maxConfigBytes   = 4 << 20

	// Docker 的清单类型（OCI 以外的旧写法，结构相同）
	mediaTypeDockerManifestList = "application/vnd.docker.distribution.manifest.list.v2+json"
	mediaTypeDockerManifest     = "application/vnd.docker.distribution.manifest.v2+json"

	// attestationRefType buildx 把来源证明作为索引里平台为 unknown 的一项，⛔ 不当成镜像
	attestationRefType = "vnd.docker.reference.type"
)

// OCIReader 按 OCI Distribution 协议匿名读（Docker Hub、GHCR、自建仓库同一实现）。并发安全
type OCIReader struct {
	client *auth.Client
	// PlainHTTP 只给测试用（本地假镜像仓库）
	PlainHTTP bool
	now       func() time.Time
}

// NewOCIReader timeout = 每个 HTTP 请求的超时（含取匿名令牌）
func NewOCIReader(timeout time.Duration) *OCIReader {
	return &OCIReader{
		client: &auth.Client{
			Client: &http.Client{Timeout: timeout},
			Header: http.Header{"User-Agent": {"AtlHyper"}},
			Cache:  auth.NewCache(),
		},
		now: time.Now,
	}
}

// FetchImageMeta 见 Fetcher：先读摘要对应的清单；是索引时记下索引的标注、按平台选清单再读；读清单的标注、再读配置的标签
func (r *OCIReader) FetchImageMeta(ctx context.Context, repository, digest string, platform Platform) Meta {
	m := Meta{Digest: digest, Repository: repository, FetchedAt: r.now()}
	repo, err := remote.NewRepository(repository + "@" + digest)
	if err != nil {
		m.Status = StatusUnsupported
		return m
	}
	repo.Client, repo.PlainHTTP, repo.MaxMetadataBytes = r.client, r.PlainHTTP, maxManifestBytes

	desc, body, err := fetchManifest(ctx, repo, digest)
	if err != nil {
		m.Status = statusOf(err)
		return m
	}
	var places []map[string]string // 按 索引 → 清单 → 配置 的顺序
	var froms []string
	if desc.MediaType == ocispec.MediaTypeImageIndex || desc.MediaType == mediaTypeDockerManifestList {
		var idx ocispec.Index
		if err := json.Unmarshal(body, &idx); err != nil {
			m.Status = StatusUnsupported
			return m
		}
		places, froms = append(places, idx.Annotations), append(froms, FromIndex)
		chosen, ok := pickPlatform(idx.Manifests, platform)
		m.Platform = platform.IndexKey()
		if !ok {
			m.Status = StatusUnsupported
			fill(&m, places, froms) // 索引上的标注照样记下
			if m.Source != "" || m.Revision != "" {
				m.Status = StatusOK
			}
			return m
		}
		if body, err = fetchBlob(ctx, repo, chosen, maxManifestBytes); err != nil {
			m.Status = statusOf(err)
			return m
		}
		desc = chosen
	}
	if desc.MediaType != ocispec.MediaTypeImageManifest && desc.MediaType != mediaTypeDockerManifest {
		m.Status = StatusUnsupported
		return m
	}
	var man ocispec.Manifest
	if err := json.Unmarshal(body, &man); err != nil {
		m.Status = StatusUnsupported
		return m
	}
	places, froms = append(places, man.Annotations), append(froms, FromManifest)
	cfgBody, err := fetchBlob(ctx, repo, man.Config, maxConfigBytes)
	if err != nil {
		m.Status = statusOf(err)
		return m
	}
	var cfg struct {
		Config struct {
			Labels map[string]string `json:"Labels"`
		} `json:"config"`
	}
	if err := json.Unmarshal(cfgBody, &cfg); err == nil {
		places, froms = append(places, cfg.Config.Labels), append(froms, FromConfig)
	}
	fill(&m, places, froms)
	m.Status = StatusNoAnnotation
	if m.Source != "" || m.Revision != "" {
		m.Status = StatusOK
	}
	return m
}

// fill 每样取第一处有的（现行名优先于旧名）
func fill(m *Meta, places []map[string]string, froms []string) {
	m.Source, m.SourceFrom = firstOf(places, froms, sourceKeys)
	m.Revision, m.RevisionFrom = firstOf(places, froms, revisionKeys)
}

func firstOf(places []map[string]string, froms []string, keys []string) (value, from string) {
	for _, k := range keys {
		for i, p := range places {
			if v := p[k]; v != "" {
				return v, froms[i]
			}
		}
	}
	return "", ""
}

// pickPlatform 索引里与节点平台相同的清单（不算来源证明）：系统与架构相同；有几项时按变体再选；没给平台或选不出时 false
func pickPlatform(manifests []ocispec.Descriptor, want Platform) (ocispec.Descriptor, bool) {
	if want.Architecture == "" {
		return ocispec.Descriptor{}, false
	}
	os := want.OS
	if os == "" {
		os = "linux"
	}
	var matched []ocispec.Descriptor
	for _, d := range manifests {
		if d.Platform == nil || d.Annotations[attestationRefType] != "" {
			continue
		}
		if d.Platform.OS == os && d.Platform.Architecture == want.Architecture {
			matched = append(matched, d)
		}
	}
	if len(matched) == 1 {
		return matched[0], true
	}
	for _, d := range matched {
		if d.Platform.Variant == want.Variant {
			return d, true
		}
	}
	return ocispec.Descriptor{}, false
}

func fetchManifest(ctx context.Context, repo *remote.Repository, digest string) (ocispec.Descriptor, []byte, error) {
	desc, rc, err := repo.FetchReference(ctx, digest)
	if err != nil {
		return desc, nil, err
	}
	defer rc.Close()
	if desc.Size > maxManifestBytes {
		return desc, nil, fmt.Errorf("清单太大：%d 字节", desc.Size)
	}
	body, err := content.ReadAll(rc, desc)
	return desc, body, err
}

func fetchBlob(ctx context.Context, repo *remote.Repository, desc ocispec.Descriptor, limit int64) ([]byte, error) {
	if desc.Size > limit {
		return nil, fmt.Errorf("%s 太大：%d 字节", desc.MediaType, desc.Size)
	}
	rc, err := repo.Fetch(ctx, desc)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return content.ReadAll(rc, desc)
}

// statusOf 读失败的分类：要凭据 / 没有 / 其余（按退避重读）
func statusOf(err error) string {
	var resp *errcode.ErrorResponse
	if errors.As(err, &resp) {
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return StatusUnauthorized
		case http.StatusNotFound:
			return StatusNotFound
		}
	}
	if errors.Is(err, errdef.ErrNotFound) {
		return StatusNotFound
	}
	return StatusFailed
}

var _ Fetcher = (*OCIReader)(nil)
