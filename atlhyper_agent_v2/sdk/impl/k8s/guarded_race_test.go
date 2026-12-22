package k8s

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/model_v3/command"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	k8stesting "k8s.io/client-go/testing"
)

var deploymentWrites = []string{"scale", "restart", "update_image", "set_resources"}

func generation(g int64) *int64 { return &g }

// 核对与写入之间对象被换掉或改过：不写，说清是哪一种；只是状态在变（副本数、就绪数的上报）不算改过，照常写上。
// 带不带期望（方案下发的带，页面直接点的不带）都一样
func TestWrite_TargetMovesBetweenCheckAndWrite(t *testing.T) {
	for name, tc := range map[string]struct {
		move    func(f *fakeCluster)
		code    string
		applied int
	}{
		"别处改了设定": {func(f *fakeCluster) {
			f.edit(func(d *appsv1.Deployment) { n := int32(7); d.Spec.Replicas = &n }, true)
		}, command.CodeTargetChanged, 0},
		"删掉又建了同名的": {func(f *fakeCluster) {
			f.edit(func(d *appsv1.Deployment) { d.UID, d.Generation = "uid-b", 0 }, true)
		}, command.CodeTargetReplaced, 0},
		"只是状态变了": {func(f *fakeCluster) {
			f.edit(func(d *appsv1.Deployment) { d.Status.ReadyReplicas++ }, false)
		}, "", 1},
	} {
		for _, action := range deploymentWrites {
			for _, expect := range []*command.TargetExpect{nil, {UID: "uid-a", Generation: generation(4)}} {
				t.Run(name+"/"+action, func(t *testing.T) {
					f := newFakeCluster(t)
					moved := false
					f.beforePatch = func() {
						if !moved {
							moved = true
							tc.move(f)
						}
					}
					cmd := writeCommands()[action]
					cmd.Expect = expect
					res := f.agent().Execute(context.Background(), &cmd)
					if !moved || res.Code != tc.code || res.Success != (tc.code == "") || f.applied != tc.applied {
						t.Errorf("带期望 %v：%+v，写了 %d 次", expect != nil, res, f.applied)
					}
				})
			}
		}
	}
}

// 指令期望的对象（UID 与 generation）在写之前就已经不是现在这一个：不写。只带其中一项的只比那一项；是期望的那一个照常写
func TestWrite_ExpectedTargetIsCheckedByWriter(t *testing.T) {
	for name, tc := range map[string]struct {
		expect *command.TargetExpect
		code   string
	}{
		"对象已删掉重建":        {&command.TargetExpect{UID: "uid-old", Generation: generation(4)}, command.CodeTargetReplaced},
		"设定在下发之后被改过":     {&command.TargetExpect{UID: "uid-a", Generation: generation(3)}, command.CodeTargetChanged},
		"只带 UID":         {&command.TargetExpect{UID: "uid-a"}, ""},
		"只带 generation":  {&command.TargetExpect{Generation: generation(4)}, ""},
		"是期望的那一个":        {&command.TargetExpect{UID: "uid-a", Generation: generation(4)}, ""},
		"旧版 Master 不带期望": {nil, ""},
	} {
		for _, action := range deploymentWrites {
			t.Run(name+"/"+action, func(t *testing.T) {
				f := newFakeCluster(t)
				cmd := writeCommands()[action]
				cmd.Expect = tc.expect
				res := f.agent().Execute(context.Background(), &cmd)
				if res.Code != tc.code || res.Success != (tc.code == "") || (f.applied == 1) != (tc.code == "") {
					t.Errorf("%+v，写了 %d 次", res, f.applied)
				}
			})
		}
	}
}

// 对象的状态一直在变、每次都撞上：试几次就停，回报失败（一次都没写上），不无限重试
func TestWrite_ConflictRetriesAreBounded(t *testing.T) {
	f := newFakeCluster(t)
	tries := 0
	f.beforePatch = func() {
		tries++
		f.edit(func(d *appsv1.Deployment) { d.Status.ReadyReplicas++ }, false)
	}
	cmd := writeCommands()["scale"]
	if res := f.agent().Execute(context.Background(), &cmd); res.Success || res.Code != command.CodeFailed || f.applied != 0 || tries != maxWriteAttempts {
		t.Errorf("%+v，试了 %d 次，写了 %d 次", res, tries, f.applied)
	}
}

// 封锁节点：节点的状态经常在变，撞上了重读再写；节点换了一台（UID 不同）不写
func TestWrite_NodeMovesBetweenCheckAndWrite(t *testing.T) {
	for name, tc := range map[string]struct {
		uid  types.UID
		code string
	}{"状态变了": {"node-a", ""}, "换了一台同名的": {"node-b", command.CodeTargetReplaced}} {
		t.Run(name, func(t *testing.T) {
			f := newFakeCluster(t)
			moved := false
			f.beforePatch = func() {
				if moved {
					return
				}
				moved = true
				n := f.node()
				n.UID, n.ResourceVersion = tc.uid, "101"
				if err := f.cs.Tracker().Update(corev1.SchemeGroupVersion.WithResource("nodes"), n, ""); err != nil {
					t.Fatal(err)
				}
			}
			cmd := writeCommands()["cordon"]
			res := f.agent().Execute(context.Background(), &cmd)
			if res.Code != tc.code || f.node().Spec.Unschedulable != (tc.code == "") {
				t.Errorf("%+v，封锁 %v", res, f.node().Spec.Unschedulable)
			}
		})
	}
}

// 删 Pod：读过之后、删到之前换成了另一个同名的 → API Server 按 UID 拒绝，不会删错
func TestDeletePod_ReplacedBetweenCheckAndDelete(t *testing.T) {
	f := newFakeCluster(t)
	f.cs.PrependReactor("delete", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
		opts := action.(k8stesting.DeleteActionImpl).DeleteOptions
		if opts.Preconditions != nil && opts.Preconditions.UID != nil && *opts.Preconditions.UID != "pod-b" { // 现在在那里的是 pod-b
			return true, nil, apierrors.NewConflict(action.GetResource().GroupResource(), "checkout-0", errors.New("Precondition failed: UID in precondition"))
		}
		return true, nil, nil // 没带前置条件：真的会把 pod-b 删掉
	})
	read := false
	f.cs.PrependReactor("get", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		uid := types.UID("pod-a")
		if read {
			uid = "pod-b"
		}
		read = true
		return true, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "checkout-0", Namespace: "shop", UID: uid, CreationTimestamp: metav1.NewTime(issuedAt.Add(-time.Hour))}}, nil
	})
	cmd := command.Command{ID: "cmd-del", Action: command.ActionDelete, Kind: "Pod", Namespace: "shop", Name: "checkout-0", Source: command.SourceWeb, CreatedAt: issuedAt}
	if res := f.agent().Execute(context.Background(), &cmd); res.Success || res.Code != command.CodeTargetReplaced {
		t.Errorf("%+v", res)
	}
}
