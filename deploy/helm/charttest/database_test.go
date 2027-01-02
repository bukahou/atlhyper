package charttest

import (
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
)

// 主库放在装的人自己的 MySQL 或 TiDB 里：连接地址只从他建的 Secret 里引用；主控不往盘上写什么，就不要那块卷。默认（sqlite）没有这几样
func TestMasterDatabase_YourOwn(t *testing.T) {
	const claim = releaseName + "-controller-data"
	for name, c := range map[string]struct {
		set  []string
		mine bool
	}{
		"默认":  {nil, false},
		"自己的": {[]string{"master.database.type=mysql", "master.database.existingSecret=my-database"}, true},
		"自己的，还留着以前指定的卷": {[]string{"master.database.type=mysql", "master.database.existingSecret=my-database", "master.persistence.existingClaim=old"}, true},
	} {
		ms := mustRender(t, render{cluster: newFakeCluster(t), set: c.set})
		pod := get[*appsv1.Deployment](t, ms, "Deployment", releaseName+"-controller").Spec.Template.Spec
		env := map[string]corev1.EnvVar{}
		for _, e := range pod.Containers[0].Env {
			env[e.Name] = e
		}
		kind, address := env["MASTER_DB_TYPE"], env["MASTER_DB_DSN"]
		if !c.mine {
			if kind.Name != "" || address.Name != "" || ms.find("PersistentVolumeClaim", claim) == nil {
				t.Errorf("%s：不该说是哪种库，卷要有：%+v %+v", name, kind, address)
			}
			continue
		}
		if kind.Value != "mysql" || address.Value != "" || address.ValueFrom == nil || address.ValueFrom.SecretKeyRef == nil ||
			address.ValueFrom.SecretKeyRef.Name != "my-database" || address.ValueFrom.SecretKeyRef.Key != "MASTER_DB_DSN" {
			t.Errorf("%s：连接地址要从 my-database 的 MASTER_DB_DSN 里引用：%+v %+v", name, kind, address)
		}
		if ms.find("PersistentVolumeClaim", claim) != nil {
			t.Errorf("%s：用不着的卷也建了", name)
		}
		for _, v := range pod.Volumes {
			if v.PersistentVolumeClaim != nil {
				t.Errorf("%s：还挂着卷 %s", name, v.PersistentVolumeClaim.ClaimName)
			}
		}
		for _, m := range pod.Containers[0].VolumeMounts {
			if m.MountPath == "/app/data" {
				t.Errorf("%s：还挂着 /app/data", name)
			}
		}
	}
}

// 装完说清备份归谁；用自带的那一种时不说
func TestNotes_YourOwnDatabase(t *testing.T) {
	const said = "AtlHyper does not back it up"
	if got := notes(t, render{cluster: newFakeCluster(t), set: []string{"master.database.type=mysql", "master.database.existingSecret=my-database"}}); !strings.Contains(got, said) || !strings.Contains(got, "my-database") {
		t.Errorf("没有说备份归谁：%s", got)
	}
	if got := notes(t, render{cluster: newFakeCluster(t)}); strings.Contains(got, said) {
		t.Errorf("库由 AtlHyper 自己存着，不该提：%s", got)
	}
}
