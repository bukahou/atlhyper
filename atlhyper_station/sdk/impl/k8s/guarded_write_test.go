package k8s

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository"
	k8srepo "AtlHyper/atlhyper_station/repository/k8s"
	"AtlHyper/atlhyper_station/service"
	commandsvc "AtlHyper/atlhyper_station/service/command"
	"AtlHyper/atlhyper_station/testutil/mock"
	"AtlHyper/model/command"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/strategicpatch"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// fakeCluster 假的 API Server：补丁按 K8s 的规矩落——每写一次 resourceVersion 变，设定（spec）变了 generation 加一，
// 补丁带的 resourceVersion 不是现在的就回 409。只有一个 Deployment（shop/checkout）、一个 Pod、一个节点
type fakeCluster struct {
	t  *testing.T
	cs *fake.Clientset
	rv int
	// beforePatch 补丁到达、还没落之前插一段（别处恰好在这时改了对象）；每次补丁调一次
	beforePatch func()
	// afterPatch 补丁落了之后回给客户端什么错（连接断了、超时）；nil = 正常
	afterPatch error
	// refusePatch 补丁没落，直接回这个错
	refusePatch error
	applied     int // 真正落下去几次
}

func newFakeCluster(t *testing.T) *fakeCluster {
	replicas := int32(2)
	created := metav1.NewTime(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "checkout", Namespace: "shop", UID: "uid-a", Generation: 4, ResourceVersion: "100", CreationTimestamp: created},
		Spec:       appsv1.DeploymentSpec{Replicas: &replicas, Template: podTemplate("app")},
	}
	deploy.Spec.Template.Spec.Containers[0].Resources.Limits = corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("512Mi")}
	f := &fakeCluster{t: t, rv: 100}
	f.cs = fake.NewSimpleClientset(deploy,
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "checkout-0", Namespace: "shop", UID: "pod-a", CreationTimestamp: created}},
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-1", UID: "node-a", ResourceVersion: "100"}})
	f.cs.PrependReactor("patch", "*", f.patch)
	return f
}

func (f *fakeCluster) deployment() *appsv1.Deployment {
	f.t.Helper()
	d, err := f.cs.Tracker().Get(schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}, "shop", "checkout")
	if err != nil {
		f.t.Fatal(err)
	}
	return d.(*appsv1.Deployment).DeepCopy()
}

func (f *fakeCluster) node() *corev1.Node {
	f.t.Helper()
	n, err := f.cs.Tracker().Get(corev1.SchemeGroupVersion.WithResource("nodes"), "", "node-1")
	if err != nil {
		f.t.Fatal(err)
	}
	return n.(*corev1.Node).DeepCopy()
}

// edit 别处改了 Deployment：resourceVersion 必变，设定变了 generation 加一
func (f *fakeCluster) edit(change func(d *appsv1.Deployment), specChanged bool) {
	f.t.Helper()
	d := f.deployment()
	change(d)
	f.rv++
	d.ResourceVersion = strconv.Itoa(f.rv)
	if specChanged {
		d.Generation++
	}
	if err := f.cs.Tracker().Update(schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}, d, "shop"); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeCluster) patch(action k8stesting.Action) (bool, runtime.Object, error) {
	p := action.(k8stesting.PatchAction)
	if p.GetPatchType() != types.StrategicMergePatchType {
		f.t.Errorf("补丁类型 %s", p.GetPatchType())
	}
	if f.beforePatch != nil {
		f.beforePatch()
	}
	if f.refusePatch != nil {
		return true, nil, f.refusePatch
	}
	var want struct {
		Metadata struct {
			ResourceVersion string `json:"resourceVersion"`
		} `json:"metadata"`
		Spec json.RawMessage `json:"spec"`
	}
	if err := json.Unmarshal(p.GetPatch(), &want); err != nil {
		f.t.Fatal(err)
	}
	current, err := f.cs.Tracker().Get(p.GetResource(), p.GetNamespace(), p.GetName())
	if err != nil {
		return true, nil, err
	}
	meta := current.(metav1.Object)
	if want.Metadata.ResourceVersion != "" && want.Metadata.ResourceVersion != meta.GetResourceVersion() {
		return true, nil, apierrors.NewConflict(p.GetResource().GroupResource(), p.GetName(), errors.New("the object has been modified"))
	}
	before, err := json.Marshal(current)
	if err != nil {
		f.t.Fatal(err)
	}
	next := current.DeepCopyObject()
	merged, err := strategicpatch.StrategicMergePatch(before, p.GetPatch(), next)
	if err != nil {
		f.t.Fatal(err)
	}
	next = newLike(current)
	if err := json.Unmarshal(merged, next); err != nil {
		f.t.Fatal(err)
	}
	f.rv++
	next.(metav1.Object).SetResourceVersion(strconv.Itoa(f.rv))
	if len(want.Spec) > 0 {
		next.(metav1.Object).SetGeneration(meta.GetGeneration() + 1)
	}
	if err := f.cs.Tracker().Update(p.GetResource(), next, p.GetNamespace()); err != nil {
		f.t.Fatal(err)
	}
	f.applied++
	return true, next, f.afterPatch
}

func newLike(o runtime.Object) runtime.Object {
	if _, ok := o.(*corev1.Node); ok {
		return &corev1.Node{}
	}
	return &appsv1.Deployment{}
}

// agent 一个 Agent 进程：每次都是新建的（重建之后内存里什么都不剩）
func (f *fakeCluster) agent() service.CommandService {
	var repo repository.GenericRepository = k8srepo.NewGenericRepository(&Client{clientset: f.cs})
	return commandsvc.NewCommandService(commandsvc.Deps{ClusterID: "c1", Pods: &mock.PodRepository{}, Generic: repo})
}

var issuedAt = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

// writeCommands 每种写动作一条指令（对象都在假集群里）
func writeCommands() map[string]command.Command {
	target := func(id, action string, params map[string]any) command.Command {
		return command.Command{ID: id, Action: action, Kind: "Deployment", Namespace: "shop", Name: "checkout", Source: command.SourceWeb, Params: params, CreatedAt: issuedAt}
	}
	return map[string]command.Command{
		"scale":         target("cmd-scale", command.ActionScale, map[string]any{"replicas": 3}),
		"restart":       target("cmd-restart", command.ActionRestart, nil),
		"update_image":  target("cmd-image", command.ActionUpdateImage, map[string]any{"container": "app", "image": "app:v2"}),
		"set_resources": target("cmd-res", command.ActionSetResources, map[string]any{"container": "app", "limits": map[string]any{"memory": "1Gi"}}),
		"cordon":        {ID: "cmd-cordon", Action: command.ActionCordon, Kind: "Node", Name: "node-1", Source: command.SourceWeb, CreatedAt: issuedAt},
		"uncordon":      {ID: "cmd-uncordon", Action: command.ActionUncordon, Kind: "Node", Name: "node-1", Source: command.SourceWeb, CreatedAt: issuedAt},
	}
}

// 同一条指令交给重建后的 Agent（或同一个 Agent 又收到一次）：对象上已记着这条指令 → 不写第二次，回报照旧是成功
func TestWrite_SameCommandNeverAppliedTwice(t *testing.T) {
	for name, cmd := range writeCommands() {
		t.Run(name, func(t *testing.T) {
			f := newFakeCluster(t)
			for i := 0; i < 3; i++ {
				if res := f.agent().Execute(context.Background(), &cmd); !res.Success {
					t.Fatalf("第 %d 次：%+v", i+1, res)
				}
			}
			if f.applied != 1 {
				t.Errorf("写了 %d 次", f.applied)
			}
			// 别处在这之后又改过：仍认得出已经写过，不把别人的改动盖掉
			f.edit(func(d *appsv1.Deployment) { n := int32(7); d.Spec.Replicas = &n }, true)
			if res := f.agent().Execute(context.Background(), &cmd); !res.Success || f.applied != 1 {
				t.Errorf("别处改过之后再来一次：%+v，写了 %d 次", res, f.applied)
			}
		})
	}
}

// 对象上记着更晚的指令：这条来晚了，分不清之前写没写过 → 不写，回报「没法确认」。更晚的指令照常写
func TestWrite_OlderThanLastCommandIsNotWritten(t *testing.T) {
	f := newFakeCluster(t)
	older, newer := writeCommands()["scale"], writeCommands()["restart"]
	newer.CreatedAt = issuedAt.Add(time.Second)
	if res := f.agent().Execute(context.Background(), &newer); !res.Success {
		t.Fatalf("%+v", res)
	}
	res := f.agent().Execute(context.Background(), &older)
	if res.Success || res.Code != command.CodeWriteUnverified || f.applied != 1 {
		t.Errorf("来晚的那条：%+v，写了 %d 次", res, f.applied)
	}
	next := writeCommands()["update_image"]
	next.CreatedAt = issuedAt.Add(time.Minute)
	if res := f.agent().Execute(context.Background(), &next); !res.Success || f.applied != 2 {
		t.Errorf("之后的新指令照常写：%+v，写了 %d 次", res, f.applied)
	}
}

// 写请求发出去了、没等到答复：回读对象，写上了就是成功；没看到就是「没法确认」，⛔ 不重写。明确被拒的照旧按原因回报
func TestWrite_LostResponseIsVerifiedNotRepeated(t *testing.T) {
	timeout := apierrors.NewTimeoutError("request timed out", 1)
	for name, tc := range map[string]struct {
		after, refuse error
		success       bool
		code          string
		applied       int
	}{
		"写上了，答复丢了":     {after: errors.New("connection reset by peer"), success: true, applied: 1},
		"写上了，超时":       {after: timeout, success: true, applied: 1},
		"没看到写上，超时":     {refuse: timeout, code: command.CodeWriteUnverified},
		"没看到写上，执行时限到了": {refuse: fmt.Errorf("patch: %w", context.DeadlineExceeded), code: command.CodeWriteUnverified},
		"明确没权限":        {refuse: apierrors.NewForbidden(schema.GroupResource{Group: "apps", Resource: "deployments"}, "checkout", errors.New("no")), code: command.CodeForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeCluster(t)
			f.afterPatch, f.refusePatch = tc.after, tc.refuse
			cmd := writeCommands()["set_resources"]
			res := f.agent().Execute(context.Background(), &cmd)
			if res.Success != tc.success || res.Code != tc.code || f.applied != tc.applied {
				t.Errorf("%+v，写了 %d 次", res, f.applied)
			}
		})
	}
}

// 删 Pod 按名字删：指令建立之后才建的同名 Pod（StatefulSet 重建出来的）不是当时看的那一个，不删
func TestDeletePod_RecreatedPodIsNotDeleted(t *testing.T) {
	cmd := command.Command{ID: "cmd-del", Action: command.ActionDelete, Kind: "Pod", Namespace: "shop", Name: "checkout-0", Source: command.SourceWeb, CreatedAt: issuedAt}
	f := newFakeCluster(t)
	if res := f.agent().Execute(context.Background(), &cmd); !res.Success {
		t.Fatalf("第一次：%+v", res)
	}
	recreated := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "checkout-0", Namespace: "shop", UID: "pod-b", CreationTimestamp: metav1.NewTime(issuedAt.Add(3 * time.Second))}}
	if err := f.cs.Tracker().Add(recreated); err != nil {
		t.Fatal(err)
	}
	if res := f.agent().Execute(context.Background(), &cmd); res.Success || res.Code != command.CodeTargetReplaced {
		t.Errorf("重建出来的同名 Pod 不该删：%+v", res)
	}
	if _, err := f.cs.CoreV1().Pods("shop").Get(context.Background(), "checkout-0", metav1.GetOptions{}); err != nil {
		t.Errorf("Pod 应还在：%v", err)
	}
}
