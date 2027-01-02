//go:build realcluster

package realcluster

import (
	"strings"
	"testing"
	"time"
)

// ownDatabase 主控的东西真的在那台 MySQL 里：库里有这个集群，主控没有自己的卷；换一个新的主控起来，账号照样登得进、事件一件不少
func ownDatabase(t *testing.T, c *client) {
	const ask = `docker exec atlhyper-realmysql mysql -uroot -ptest-only-password -Nse "SELECT cluster_id FROM atlhyper.clusters" 2>/dev/null`
	if got := strings.TrimSpace(shell(t, ask)); got != c.cluster {
		t.Errorf("MySQL 里登记的集群是 %q，应是 %q", got, c.cluster)
	}
	if claims := kubectl(t, "get", "pvc", "--namespace", "atlhyper", "--output", "name"); strings.Contains(claims, "controller") {
		t.Errorf("主控不往盘上写，却还有它的卷：%s", claims)
	}
	before := c.incidents(t)
	if len(before) == 0 {
		t.Fatal("前面报过事件，这里一件都没有")
	}
	kubectl(t, "rollout", "restart", "--namespace", "atlhyper", "deployment/atlhyper-controller")
	kubectl(t, "rollout", "status", "--namespace", "atlhyper", "deployment/atlhyper-controller", "--timeout=5m")
	eventually(t, time.Minute, c.signIn) // 新的 Pod 就绪之后，转发规则要过一会儿才指到它
	kept := map[string]bool{}
	for _, i := range c.incidents(t) {
		kept[i.ID] = true
	}
	for _, i := range before {
		if !kept[i.ID] {
			t.Errorf("重启之后少了这件事件：%+v", i)
		}
	}
}
