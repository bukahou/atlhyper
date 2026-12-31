package sight

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"AtlHyper/atlhyper_agent/namedfiles"
)

// Access 一个地方能拿来做什么；目录连同它里面的
type Access int

const (
	Read  Access = iota + 1 // 读
	List                    // 只看得到有哪些名字
	Run                     // 读，也能当程序跑、当库装进来
	Write                   // 读、写、建、改名、删
)

// Place 看得到的一个地方
type Place struct {
	Path   string
	Access Access
	// Once 只在刚起来时读：以后换成了别的也不要紧
	Once bool
}

func places(access Access, paths ...string) []Place {
	out := make([]Place, len(paths))
	for i, path := range paths {
		out[i] = Place{Path: path, Access: access}
	}
	return out
}

func once(access Access, paths ...string) []Place {
	out := places(access, paths...)
	for i := range out {
		out[i].Once = true
	}
	return out
}

// anywhere 哪种跑法都要的
func anywhere() []Place {
	return slices.Concat(
		// 自己能用多少 CPU 与内存、用了多少；外面的机器上，机器的指标也从这里读。⛔ 不能只给里面的几个文件：
		// /proc 里的是读的时候才编出来的，内存紧时内核会收走再编一个，规则认的是原来那一个
		places(Read, "/proc", "/sys"),
		// 找得到 Station、主控。systemd-resolved 与 resolvconf 常常把写好的整个换掉，所以给它们的目录
		places(Read, "/etc/resolv.conf", "/etc/hosts", "/etc/nsswitch.conf", "/run/systemd/resolve", "/run/resolvconf"),
		// 时区；是哪种系统、哪一版
		places(Read, "/etc/localtime", "/usr/share/zoneinfo", "/etc/os-release", "/usr/lib/os-release"),
		certificates(),
	)
}

// certificates 认不认主控的证书要的：标准库找的那几处（crypto/x509 的 root_linux.go），与里面的软链接指着的地方。一个进程只读一次。
// ⛔ 不给整个 /etc/ssl、/etc/pki：里面还放着私钥
func certificates() []Place {
	out := once(Read,
		"/etc/ssl/certs", "/etc/ssl/certs/ca-certificates.crt", "/etc/ssl/ca-bundle.pem", "/etc/ssl/cert.pem",
		"/etc/pki/tls/certs", "/etc/pki/tls/certs/ca-bundle.crt", "/etc/pki/tls/cacert.pem", "/etc/pki/ca-trust/extracted/pem",
		"/usr/share/ca-certificates", "/usr/local/share/ca-certificates", "/usr/share/pki", "/var/lib/ca-certificates")
	if file := os.Getenv("SSL_CERT_FILE"); file != "" {
		out = append(out, once(Read, file)...)
	}
	return append(out, once(Read, filepath.SplitList(os.Getenv("SSL_CERT_DIR"))...)...)
}

// libraries 不是静态编的程序起来时要的
func libraries() []Place {
	return append(once(Run, "/lib", "/lib64", "/usr/lib", "/usr/lib64", "/nix/store"), once(Read, "/etc/ld.so.cache", "/etc/ld.so.preload")...)
}

// Node 集群里的一台节点上收什么；空着的不收
type Node struct {
	Proc, Sys string // 节点的 /proc、/sys 挂在哪
	Token     string // 抓 kubelet 用的令牌与集群的证书在哪个目录
	Logs      string // 容器日志的目录
	Positions string // 日志读到哪了记在哪个目录
	Disks     string // 盘的健康写在哪个目录，只读
}

// OfNode 集群里的一台节点。节点的根目录不在里面：只问它上面各个磁盘用了多少，不读文件
func OfNode(n Node) []Place {
	out := append(anywhere(), places(Read, n.Proc, n.Sys, n.Token, n.Logs, n.Disks)...)
	if n.Logs != "" {
		// 容器运行时是 Docker 时 /var/log/pods 里的是软链接，指着这里；安装包不挂它，自己写清单挂了的才有
		out = append(out, places(Read, "/var/lib/docker/containers")...)
	}
	return named(append(out, places(Write, n.Positions)...))
}

// Machine 一台外面的机器
type Machine struct {
	State    []string // 各块存东西的目录
	Runtime  string   // 现在怎样、要换程序的请求写在哪
	Programs string   // 程序在哪；换得怎样了也写在那里
	Runs     string   // atlhyper-run 记下的在哪几个目录，可以带 *
	LogFile  string   // 自己说的话写在哪个文件；归 journald 的没有
	List     string   // 准许读哪些文件的名单
	Disks    string   // 盘的健康写在哪个文件
	Files    []namedfiles.Allowed
	Docker   string // Docker 把东西放在哪个目录
}

// OfMachine 一台外面的机器。连 Docker、系统总线的套接字不归这一层管，不用写
func OfMachine(m Machine) []Place {
	out := slices.Concat(anywhere(),
		places(Write, m.State...), places(Write, m.Runtime, m.LogFile), places(Read, m.Programs), once(Read, m.List),
		// 系统日志由 journalctl 读，定时器、Docker 停没停问 systemctl：程序自己、它们的库、不交东西给它们时接的 /dev/null
		places(Read, "/var/log/journal", "/run/log/journal", "/etc/machine-id"),
		places(Run, installed("journalctl"), installed("systemctl")),
		libraries(),
		places(Write, os.DevNull),
		places(Read, "/etc/group"), // 有没有 docker 这个组：要不要再跑一次安装的命令
	)
	if m.Disks != "" {
		out = append(out, places(Read, filepath.Dir(m.Disks))...)
	}
	if m.Runs != "" {
		out = append(out, places(Read, fixedPart(m.Runs))...)
	}
	if m.Docker != "" { // 容器自己的文件（overlay2、volumes）不看，只要这一个：在的容器、它们的日志
		out = append(out, places(Read, filepath.Join(m.Docker, "containers"))...)
	}
	for _, file := range m.Files {
		out = append(out, ofNamedFile(file)...)
	}
	return named(out)
}

// ofNamedFile 点名的日志文件给它所在的目录：日志轮转会换一个新的文件。目录还没有的，先给上面最近的、已经有的那一层，下一次起来再收窄。
// 就在根目录下的只给那几个文件，⛔ 不给整个根目录
func ofNamedFile(file namedfiles.Allowed) (out []Place) {
	dir, pattern := file.Dir()
	for existing := dir; existing != "/"; existing = filepath.Dir(existing) {
		if idOf(existing) != "" {
			out = places(Read, existing)
			break
		}
	}
	if dir == "/" {
		if pattern {
			out = places(List, "/")
		}
		found, _ := filepath.Glob(file.Pattern)
		out = append(out, places(Read, found...)...)
	}
	for _, link := range file.Links {
		if link != "/" {
			out = append(out, places(Read, link)...)
		} else {
			out = append(out, places(Read, file.Pattern)...)
		}
	}
	return out
}

// installed 一个装在系统里的程序真的在哪；没有装的为空
func installed(program string) string {
	path, err := exec.LookPath(program)
	if err != nil {
		return ""
	}
	return path
}

// fixedPart 前面没有通配符的那几层
func fixedPart(pattern string) string {
	dir, _ := namedfiles.Allowed{Real: pattern}.Dir()
	return dir
}

// named 去掉空着的
func named(list []Place) []Place {
	return slices.DeleteFunc(list, func(p Place) bool { return p.Path == "" })
}
