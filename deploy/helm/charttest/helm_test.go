// Package charttest 只有测试：渲染安装包（deploy/helm/atlhyper），核对渲染出来的东西合法、彼此对得上，
// 也和程序的配置、查询、权限对得上。
//
// 要用到 helm 3。本机没有时测试失败而不是跳过：跳过了没人看得出这一整块没测。
// 全程不连真实的集群：helm 的 KUBECONFIG 固定指向空文件，要「集群」的用例指向测试自带的假 API（fakecluster_test.go）。
package charttest

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/serializer/json"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/kubernetes/scheme"
)

const (
	chartDir    = "../atlhyper"
	repoRoot    = "../../.."
	releaseName = "atlhyper"
	releaseNS   = "observability"
)

// baseValues 每次渲染都要给的两项
var baseValues = []string{"clusterId=shop", "image.tag=v1.0.0-abc1234"}

// render 一次渲染要的东西
type render struct {
	chart              string   // 安装包的目录；空 = chartDir
	release, namespace string   // 空 = releaseName / releaseNS
	set                []string // --set 的「键=值」，在 baseValues 之后
	values             string   // 一份 values 文件的内容；空 = 不带
	bare               bool     // 不带 baseValues
	cluster            *fakeCluster
	upgrade            bool
	kubeVersion        string // 空 = 没有集群时用 helm 自带的那一版
}

// helmCommand 渲染用的子命令
const helmCommand = "template"

// run 渲染；返回标准输出与错误（带 helm 打出来的原因）
func (r render) run(t *testing.T) (string, error) {
	t.Helper()
	helm, err := exec.LookPath("helm")
	if err != nil {
		t.Fatal("这些测试要用 helm 3（https://helm.sh/docs/intro/install/），PATH 里没有。装好再跑")
	}
	if r.release == "" {
		r.release = releaseName
	}
	if r.namespace == "" {
		r.namespace = releaseNS
	}
	if r.chart == "" {
		r.chart = chartDir
	}
	args := []string{helmCommand, r.release, r.chart, "--namespace", r.namespace}
	set := r.set
	if !r.bare {
		set = append(append([]string{}, baseValues...), r.set...)
	}
	for _, s := range set {
		args = append(args, "--set", s)
	}
	if r.values != "" {
		path := filepath.Join(t.TempDir(), "values.yaml")
		if err := os.WriteFile(path, []byte(r.values), 0o600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "--values", path)
	}
	kubeconfig := os.DevNull
	if r.cluster != nil {
		kubeconfig = r.cluster.kubeconfig(t)
		// 字段对不对由 strictDecoder 核对；假 API 不提供 OpenAPI，较新的 helm 渲染时会去取
		args = append(args, "--dry-run=server", "--disable-openapi-validation")
	}
	if r.upgrade {
		args = append(args, "--is-upgrade")
	}
	if r.kubeVersion != "" {
		args = append(args, "--kube-version", r.kubeVersion)
	}
	cmd := exec.Command(helm, args...)
	home := t.TempDir()
	// 不继承本机的环境：⛔ 不能碰到真的 kubeconfig 与 helm 设置
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "KUBECONFIG=" + kubeconfig,
		"HELM_CACHE_HOME=" + home, "HELM_CONFIG_HOME=" + home, "HELM_DATA_HOME=" + home}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// mustRender 渲染并按 K8s 的类型严格解析
func mustRender(t *testing.T, r render) manifests {
	t.Helper()
	out, err := r.run(t)
	if err != nil {
		t.Fatalf("渲染失败：%v", err)
	}
	return parseManifests(t, out)
}

// manifest 渲染出来的一个对象
type manifest struct {
	text      string // 原文（带 # Source 那一行）
	kind      string
	name      string
	namespace string
	object    runtime.Object // 类型化的对象；HTTPRoute 不是 K8s 自带的类型，为 nil
}

type manifests []manifest

var documentSeparator = regexp.MustCompile(`(?m)^---\n`)

// strictDecoder 不认识的字段、重复的字段都算错。写错的字段名 K8s 默认只是不理，装完才发现没生效
var strictDecoder = json.NewSerializerWithOptions(json.DefaultMetaFactory, scheme.Scheme, scheme.Scheme, json.SerializerOptions{Yaml: true, Strict: true})

func parseManifests(t *testing.T, rendered string) manifests {
	t.Helper()
	var out manifests
	for _, doc := range documentSeparator.Split(rendered, -1) {
		var meta struct {
			Kind     string
			Metadata struct{ Name, Namespace string }
		}
		if err := yaml.Unmarshal([]byte(doc), &meta); err != nil {
			t.Fatalf("不是合法的 YAML：%v\n%s", err, doc)
		}
		if meta.Kind == "" {
			continue // 只有注释的一段
		}
		m := manifest{text: doc, kind: meta.Kind, name: meta.Metadata.Name, namespace: meta.Metadata.Namespace}
		if m.kind != "HTTPRoute" {
			object, _, err := strictDecoder.Decode([]byte(doc), nil, nil)
			if err != nil {
				t.Fatalf("%s/%s 按 K8s 的类型解析不过：%v", m.kind, m.name, err)
			}
			m.object = object
		}
		out = append(out, m)
	}
	if len(out) == 0 {
		t.Fatal("一个对象都没渲染出来")
	}
	return out
}

// find 取一个对象；没有时为 nil
func (ms manifests) find(kind, name string) runtime.Object {
	for _, m := range ms {
		if m.kind == kind && m.name == name {
			return m.object
		}
	}
	return nil
}

func (ms manifests) ids() []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.kind+"/"+m.name)
	}
	return out
}

// get 取一个对象并转成它的类型，没有就失败
func get[T runtime.Object](t *testing.T, ms manifests, kind, name string) T {
	t.Helper()
	object, ok := ms.find(kind, name).(T)
	if !ok {
		t.Fatalf("没有 %s/%s，渲染出来的是 %v", kind, name, ms.ids())
	}
	return object
}
