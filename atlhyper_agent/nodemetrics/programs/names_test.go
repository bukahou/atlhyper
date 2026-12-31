package programs

import (
	"strings"
	"testing"
)

// secret 真的命令行里会有的那种参数：一个字都不许出现在名字里
const secret = "s3cretPassw0rd"

func TestNameOf(t *testing.T) {
	for _, c := range []struct {
		comm string
		args []string
		want string
	}{
		// 程序自己的名字就够，不看参数
		{"nginx", []string{"nginx: worker process"}, "nginx"},
		{"mysqldump", []string{"mysqldump", "-uroot", "-p" + secret, "shop"}, "mysqldump"},
		{"npm run build -", []string{"npm run build --token=" + secret}, "npm"},
		{"(sd-pam)", nil, "sd-pam"},
		{"backup.py", []string{"/usr/bin/python3", "/opt/backup.py", "--password", secret}, "backup.py"},
		// 太长被内核截断了的
		{"kube-controller", []string{"/usr/bin/kube-controller-manager", "--token=" + secret}, "kube-controller-manager"},
		{"nightly-backup-", []string{"/usr/bin/python3", "/opt/nightly-backup-of-shop.py", secret}, "nightly-backup-of-shop.py"},
		{"nightly-backup-", []string{"sh", "x", "nightly-backup-" + secret}, "nightly-backup-"},
		// 解释器：写脚本的文件名
		{"python3", []string{"python3", "/opt/backup.py", "--password", secret}, "backup.py"},
		{"python3.12", []string{"python3", "-u", "-X", "dev", "backup.py", secret + ".py"}, "backup.py"},
		{"python3", []string{"python3", "-m", "http.server", secret}, "http.server"},
		{"python3", []string{"python3", "-c", "password='" + secret + "'; import run.py"}, "python3"},
		{"python3", []string{"python3", "-W", secret}, "python3"},
		{"bash", []string{"bash", "/usr/local/bin/sync-photos", secret}, "sync-photos"},
		{"bash", []string{"bash", "-c", "curl -u alice:" + secret + " https://example.com/install.sh"}, "bash"},
		{"bash", []string{"bash", "-lc", "/opt/" + secret + ".sh"}, "bash"},
		{"bash", []string{"bash", "-x", secret}, "bash"},
		{"bash", []string{"bash"}, "bash"},
		{"sh", []string{"sh", "-e", "PASSWORD=" + secret + ".sh"}, "sh"},
		{"node", []string{"node", "--require", "./tracing.js", "/srv/server.js", "--key", secret}, "server.js"},
		{"node", []string{"node", "-r", secret, "server.js"}, "server.js"},
		{"node", []string{"node", "--key", secret, "server.js"}, "node"}, // 认不准时宁可不写
		{"node-MainThread", []string{"/usr/bin/node", "server.js"}, "server.js"},
		{"MainThread", []string{"/opt/agent/run", secret}, "run"},
		{"MainThread", []string{"title " + secret}, "MainThread"},
		{"java", []string{"java", "-Dpassword=" + secret, "-Xmx1g", "-jar", "/opt/shop.jar", secret}, "shop.jar"},
		{"java", []string{"java", "-cp", "/opt/lib/*", "com.example.Main", secret + ".jar"}, "java"},
		{"deno", []string{"deno", "run", "--allow-net", "shop.ts", secret}, "shop.ts"},
		{"perl", []string{"perl", "-ne", "print '" + secret + ".pl'"}, "perl"},
		{"php", []string{"php", "https://alice:" + secret + "@example.com/a.php"}, "php"},
		{"mysql", nil, "mysql"},
		{"💥", []string{secret}, ""},
	} {
		got := nameOf(c.comm, func() []string { return c.args })
		if got != c.want {
			t.Errorf("%s %q：叫 %q，要 %q", c.comm, c.args, got, c.want)
		}
		if strings.Contains(got, secret) {
			t.Errorf("%s：参数漏进了名字：%q", c.comm, got)
		}
	}
}

func TestSplitArguments(t *testing.T) {
	if got := splitArguments([]byte("python3\x00/opt/a b.py\x00\x00")); len(got) != 2 || got[1] != "/opt/a b.py" {
		t.Errorf("%q", got)
	}
	if got := splitArguments(nil); got != nil {
		t.Errorf("内核自己的线程没有命令行：%q", got)
	}
}
