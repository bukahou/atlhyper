package sight

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_agent/namedfiles"
)

func reaches(list []Place, path string) bool {
	return slices.ContainsFunc(list, func(p Place) bool {
		return p.Access != List && (p.Path == path || strings.HasPrefix(path, strings.TrimSuffix(p.Path, "/")+"/"))
	})
}

// 要的都给了，别处的都没有给：密码、私钥、家目录、节点的根目录、别的容器的文件
func TestPlaces(t *testing.T) {
	logs := t.TempDir()
	t.Setenv("SSL_CERT_FILE", "/etc/own/ca.pem")
	secret := []string{"/etc/shadow", "/etc/passwd", "/etc/ssl/private/key.pem", "/etc/pki/tls/private/key.pem", "/root/.ssh/id_ed25519", "/home/alice/.ssh/id_ed25519", "/var/log/auth.log", "/run/secrets/x", "/dev/sda"}
	for name, tc := range map[string]struct {
		list    []Place
		yes, no []string
	}{
		"节点": {OfNode(Node{Proc: "/host/proc", Sys: "/host/sys", Token: "/var/run/secrets/kubernetes.io/serviceaccount", Logs: "/var/log/pods", Positions: "/var/lib/atlhyper-agent"}),
			[]string{"/host/proc/stat", "/host/sys/class/hwmon", "/var/run/secrets/kubernetes.io/serviceaccount/token", "/var/log/pods/shop_web/web/0.log", "/var/lib/atlhyper-agent/x", "/etc/resolv.conf", "/etc/own/ca.pem"},
			[]string{"/host/root", "/host/root/etc/shadow", "/var/lib/kubelet/pods/x", "/var/log/journal/x"}},
		"节点，只收指标": {OfNode(Node{Proc: "/host/proc", Sys: "/host/sys"}), []string{"/host/proc/stat"}, []string{"/var/log/pods/x", "/var/run/secrets/kubernetes.io/serviceaccount/token"}},
		"外面的机器": {OfMachine(Machine{State: []string{"/var/lib/atlhyper-machine"}, Runtime: "/run/atlhyper-machine", Programs: "/opt/atlhyper-machine", Runs: "/var/lib/atlhyper-machine-runs/*",
			List: "/etc/atlhyper-machine/files", Docker: "/data/docker", Files: []namedfiles.Allowed{{Pattern: "/x/*.log", Real: logs + "/*.log"}, {Pattern: "/top.log", Real: "/top.log"}, {Pattern: "/l", Real: "/l", Links: []string{"/"}}}}),
			[]string{"/proc/stat", "/var/lib/atlhyper-machine/plan", "/run/atlhyper-machine/report", "/opt/atlhyper-machine/outcome", "/var/lib/atlhyper-machine-runs/alice", "/etc/atlhyper-machine/files",
				"/data/docker/containers/a/a-json.log", "/var/log/journal/x", logs + "/new.log", "/etc/group"},
			[]string{"/etc/atlhyper-machine/connection.env", "/data/docker/volumes/x", "/data/docker/overlay2/x"}},
	} {
		for _, path := range tc.yes {
			if !reaches(tc.list, path) {
				t.Errorf("%s：看不到 %s", name, path)
			}
		}
		for _, path := range append(tc.no, secret...) {
			if reaches(tc.list, path) {
				t.Errorf("%s：不该看得到 %s", name, path)
			}
		}
		for _, p := range tc.list {
			if p.Path == "/" || !filepath.IsAbs(p.Path) {
				t.Errorf("%s：给了 %q", name, p.Path)
			}
		}
	}
}

// 点名的文件给它所在的目录；目录还没有的先给上面已经有的那一层；就在根目录下的带通配符的，根目录只看得到名字
func TestPlaces_NamedFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.log"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		file namedfiles.Allowed
		want []Place
	}{
		{namedfiles.Allowed{Real: dir + "/a.log"}, places(Read, dir)},
		{namedfiles.Allowed{Real: dir + "/not/yet/*.log"}, places(Read, dir)},
		{namedfiles.Allowed{Real: dir + "/a.log", Links: []string{"/srv/logs"}}, places(Read, dir, "/srv/logs")},
		{namedfiles.Allowed{Pattern: "/no-such-*.log", Real: "/no-such-*.log"}, places(List, "/")},
		{namedfiles.Allowed{Pattern: "/no-such/x.log", Real: "/no-such/x.log"}, nil},
	} {
		if got := ofNamedFile(tc.file); !slices.Equal(got, tc.want) {
			t.Errorf("%+v：%v，应当是 %v", tc.file, got, tc.want)
		}
	}
}
