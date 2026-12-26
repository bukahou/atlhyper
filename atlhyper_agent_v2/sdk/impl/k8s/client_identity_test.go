package k8s

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"AtlHyper/atlhyper_agent_v2/sdk"

	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// kubeconfigFor 指向 server 的 kubeconfig 文件
func kubeconfigFor(t *testing.T, server string) string {
	t.Helper()
	cfg := clientcmdapi.NewConfig()
	cfg.Clusters["test"] = &clientcmdapi.Cluster{Server: server}
	cfg.Contexts["test"] = &clientcmdapi.Context{Cluster: "test"}
	cfg.CurrentContext = "test"
	path := filepath.Join(t.TempDir(), "config")
	if err := clientcmd.WriteToFile(*cfg, path); err != nil {
		t.Fatal(err)
	}
	return path
}

// API Server 把 User-Agent 里斜杠前的一段记成「谁改的」，Master 按它认出自己做的改动。
// 同一个 Agent 装在不同名字的程序里跑（这里就是测试程序），记下的都要是同一个名字
func TestNewClient_SameWriterNameInAnyProgram(t *testing.T) {
	var agents []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agents = append(agents, r.UserAgent())
		http.Error(w, "{}", http.StatusNotFound)
	}))
	defer server.Close()

	c, err := NewClient(kubeconfigFor(t, server.URL))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = c.ListNodes(context.Background(), sdk.ListOptions{}) // 只看请求带了什么：标识是整个客户端的，读写相同
	if len(agents) == 0 {
		t.Fatal("没有收到请求")
	}
	name, _, _ := strings.Cut(agents[0], "/")
	if name != "atlhyper-agent" {
		t.Errorf("记成了 %q（程序名 %s），要是 atlhyper-agent", name, filepath.Base(os.Args[0]))
	}
}
