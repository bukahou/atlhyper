package nodemetrics

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_agent/nodemetrics/readset"
)

// 集群里的节点与外面的机器看同样的文件系统、同样的几项：给节点的参数外面的机器都有，只多脚本要的几个；
// 不一样的话，同一块盘在两张表里会是两个数
func TestLibraryFlags_MachinesSeeWhatNodesSee(t *testing.T) {
	paths := Paths{Proc: "/proc", Sys: "/sys", Root: "/"}
	node := (&Config{Paths: paths}).libraryFlags()
	hidden := 0
	for _, flag := range node {
		if strings.HasPrefix(flag, "--collector.filesystem.mount-points-exclude=^/(") || strings.HasPrefix(flag, "--collector.filesystem.fs-types-exclude=^(") {
			hidden++
		}
	}
	if hidden != 2 {
		t.Fatalf("哪些文件系统不看没有写明：%q", node)
	}
	machine := (&Config{Paths: paths, Read: readset.Machine, Runs: "/runs/*"}).libraryFlags()
	if scripts := (&Config{Paths: paths, Read: readset.Scripts, Runs: "/runs/*"}).libraryFlags(); !slices.Equal(machine, scripts) {
		t.Errorf("同一个进程里的两种读法，参数要一样：\n%q\n%q", machine, scripts)
	}
	for _, flag := range node {
		if !slices.Contains(machine, flag) {
			t.Errorf("外面的机器少了 %s", flag)
		}
	}
	more := slices.DeleteFunc(slices.Clone(machine), func(flag string) bool { return slices.Contains(node, flag) })
	if want := []string{"--collector.systemd.unit-include=.+[.](service|timer)", "--collector.textfile.directory=/runs/*", "--collector.os", "--collector.systemd", "--collector.textfile"}; !slices.Equal(more, want) {
		t.Errorf("多出来的 %q", more)
	}
}

// 哪些挂载点不看：kubelet、容器运行时放在哪里都认得出它们给 Pod、容器挂的；真的盘，挂在带着这些字样的别的地方也照看
func TestHiddenMountPoints(t *testing.T) {
	const pod, static, id = "0a1b2c3d-4e5f-6071-8293-a4b5c6d7e8f9", "0a1b2c3d4e5f60718293a4b5c6d7e8f9", "0a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f9"
	hidden := regexp.MustCompile(hiddenMountPoints)
	for _, root := range []string{"/var/lib/kubelet", "/var/lib/k0s/kubelet", "/var/lib/rancher/k3s/agent/kubelet", "/var/snap/microk8s/common/var/lib/kubelet", "/data/node"} {
		for _, mount := range []string{"/pods/" + pod + "/volumes/kubernetes.io~projected/kube-api-access-x7k2p", "/pods/" + static + "/volumes/kubernetes.io~empty-dir/tmp", "/pods/" + pod + "/volume-subpaths/data/shop/0",
			"/pods/" + pod + "/volumes/kubernetes.io~csi/pvc-1/mount", "/plugins/kubernetes.io/csi/driver.example.com/" + id + "/globalmount", "/plugins/kubernetes.io/local-volume/mounts/data"} {
			if !hidden.MatchString(root + mount) {
				t.Errorf("还在看 %s", root+mount)
			}
		}
	}
	for _, mount := range []string{"/dev/shm", "/proc", "/sys/fs/cgroup", "/var/lib/k0s/kubelet/plugins/driver.example.com/mounts/a",
		"/run/k3s/containerd/io.containerd.grpc.v1.cri/sandboxes/" + id + "/shm", "/run/containerd/io.containerd.runtime.v2.task/k8s.io/shop/rootfs", "/data/docker/containers/" + id + "/mounts/shm",
		"/data/docker/rootfs/overlayfs/" + id, "/run/containers/storage/overlay-containers/" + id + "/userdata/shm", "/data/docker/volumes/shop/_data"} {
		if !hidden.MatchString(mount) {
			t.Errorf("还在看 %s", mount)
		}
	}
	for _, mount := range []string{"/", "/boot", "/boot/efi", "/media/backup/DISK", "/srv/nfs/k8s", "/srv/nfs/volumes/shop", "/run", "/run/user/1000", "/home", "/data", "/data/docker", "/var/lib", "/var/lib/docker", "/var/lib/kubelet", "/var/lib/k0s/kubelet",
		"/var/lib/k0s/kubelet/pods", "/var/lib/containerd", "/mnt/kubelet", "/mnt/kubelet-backup/disk1", "/srv/kubelet/archive", "/backup/pods/shop", "/opt/plugins/disk", "/mnt/" + pod, "/srv/volumes/_data", "/data/io.containerd"} {
		if hidden.MatchString(mount) {
			t.Errorf("真的盘也不看了：%s", mount)
		}
	}
}
