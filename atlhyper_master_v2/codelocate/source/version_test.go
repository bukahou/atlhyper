package source

import "testing"

// 镜像引用里的提交号：标签末尾（前面是开头或「-」）7–40 位十六进制；带 @摘要 的只看标签；没有标签、只有摘要的不认
func TestRevisionOfImageRef(t *testing.T) {
	cases := map[string]string{
		"ghcr.io/example-org/checkout:dev-2c6be38":                     "2c6be38",
		"registry.example.com:5000/shop/checkout:v1.0.0-53f203a":       "53f203a",
		"example/checkout:3.5.6-b26f235@sha256:" + hex64:               "b26f235",
		"example/checkout:0123456789abcdef0123456789abcdef01234567":    "0123456789abcdef0123456789abcdef01234567",
		"example/checkout@sha256:" + hex64:                             "",
		"example/checkout:latest":                                      "",
		"example/checkout:20261201":                                    "20261201",
		"example/checkout":                                             "",
		"registry.example.com:5000/shop/checkout":                      "",
		"sha256:" + hex64:                                              "",
		"example/checkout:v1-abcdefg":                                  "",
		"example/checkout:release_2c6be38":                             "",
	}
	for ref, want := range cases {
		if got := RevisionOfImageRef(ref); got != want {
			t.Errorf("%q → %q，要 %q", ref, got, want)
		}
	}
}

// service.version 里的提交号：可以是「标签@摘要」的写法（OTel Operator 按 Pod 的镜像引用注入的）
func TestRevisionOfVersion(t *testing.T) {
	cases := map[string]string{
		"3.5.6-b26f235@sha256:" + hex64: "b26f235",
		"dev-2c6be38":                   "2c6be38",
		"1.4.0":                         "",
		"":                              "",
		"2c6be38":                       "2c6be38",
	}
	for v, want := range cases {
		if got := RevisionOfVersion(v); got != want {
			t.Errorf("%q → %q，要 %q", v, got, want)
		}
	}
}

// 镜像 ID（容器状态的 imageID）：仓库 + 摘要；运行时加的前缀去掉；只有摘要时仓库为空
func TestParseImageID(t *testing.T) {
	cases := []struct{ id, repo, digest string }{
		{"ghcr.io/example-org/checkout@sha256:" + hex64, "ghcr.io/example-org/checkout", "sha256:" + hex64},
		{"docker.io/example/checkout@sha256:" + hex64, "docker.io/example/checkout", "sha256:" + hex64},
		{"docker-pullable://example/checkout@sha256:" + hex64, "docker.io/example/checkout", "sha256:" + hex64},
		{"sha256:" + hex64, "", "sha256:" + hex64},
		{"", "", ""},
		{"example/checkout:latest", "", ""},
		{"sha256:short", "", ""},
	}
	for _, c := range cases {
		repo, digest := ParseImageID(c.id)
		if repo != c.repo || digest != c.digest {
			t.Errorf("%q → (%q, %q)，要 (%q, %q)", c.id, repo, digest, c.repo, c.digest)
		}
	}
}

// 镜像引用里的仓库路径（读镜像标注用）
func TestImageRepository(t *testing.T) {
	cases := map[string]string{
		"example/checkout:1.0@sha256:" + hex64:     "docker.io/example/checkout",
		"ghcr.io/example-org/checkout:dev-2c6be38": "ghcr.io/example-org/checkout",
		"nginx":                                    "docker.io/library/nginx",
		"sha256:" + hex64:                          "",
		"Bad Ref":                                  "",
	}
	for ref, want := range cases {
		if got := ImageRepository(ref); got != want {
			t.Errorf("%q → %q，要 %q", ref, got, want)
		}
	}
}

// 规范化提交：小写、去空白；太长或带空白、控制字符的不认
func TestCleanRevision(t *testing.T) {
	if got := CleanRevision("  ABCDEF1  "); got != "abcdef1" {
		t.Errorf("小写去空白：%q", got)
	}
	for _, bad := range []string{"", "has space", "x\ny", string(make([]byte, 101))} {
		if got := CleanRevision(bad); got != "" {
			t.Errorf("%q 不该认：%q", bad, got)
		}
	}
	if ShortRevision("0123456789abcdef0123456789abcdef01234567") != "0123456" || ShortRevision("v1.2.3") != "v1.2.3" {
		t.Error("短提交号：40 位十六进制取前 7 位，其余原样")
	}
}

const hex64 = "85ef000000000000000000000000000000000000000000000000000000000000"
