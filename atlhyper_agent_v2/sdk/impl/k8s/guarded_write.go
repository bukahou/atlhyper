package k8s

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"syscall"
	"time"

	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/command"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// 写集群的每条路都走这里：先读对象核对，再写一次补丁，改动与「哪条指令写的」记在同一次写入里。
// 核对的与写的是同一个对象：补丁带着刚读到的 resourceVersion，中间被别处改过 API Server 会拒（409）；拒了就重读——
// 换了对象（UID 变）或设定变了（generation 变）不写，只是状态变了的用新的 resourceVersion 再写
// 同一条指令再来（Agent 重建过、又收到一次）时，对象上已记着它 → 不写第二次；写请求没等到答复时回读对象确认，确认不了的
// 明说没法确认，⛔ 不重写。标记只写在对象自己的注解上（不在 Pod 模板里，不触发滚动），不用另外存东西

const (
	// commandIDAnnotation 最近一次改这个对象的指令号；commandIssuedAtAnnotation 那条指令建立的时刻
	commandIDAnnotation       = "atlhyper.io/command-id"
	commandIssuedAtAnnotation = "atlhyper.io/command-issued-at"
	// verifyTimeout 写请求没等到答复时回读对象确认，最多用多久（执行时限可能已经用完，另给一份）
	verifyTimeout = 5 * time.Second
	// maxWriteAttempts 对象的状态恰好在变时最多写几次（每次都要撞上才用得到）；conflictDelay 撞上之后隔多久重读
	maxWriteAttempts = 5
	conflictDelay    = 20 * time.Millisecond
)

// patchBody 要写的补丁（strategic merge）
type patchBody map[string]any

// guardedPatch 对一个对象的一次写：read 读对象现在的样子（⛔ 不读快照），change 按现在的样子给出要改的字段，send 发补丁
type guardedPatch struct {
	read   func(ctx context.Context) (metav1.Object, error)
	change func(current metav1.Object) (patchBody, error)
	send   func(ctx context.Context, patch []byte) error
}

func (p guardedPatch) apply(ctx context.Context, guard command.WriteGuard) error {
	var first metav1.Object // 第一次核对时的对象：之后每次重读都要还是它
	for attempt := 1; ; attempt++ {
		current, err := p.read(ctx)
		if err != nil {
			return fmt.Errorf("写之前读对象失败，没有写: %w", err)
		}
		if applied, err := alreadyApplied(current, guard); applied || err != nil {
			return err
		}
		if first == nil {
			first = current
			if err := movedError(guard.Expect.Mismatch(string(current.GetUID()), current.GetGeneration())); err != nil {
				return err
			}
		} else if err := movedError(sameAs(first).Mismatch(string(current.GetUID()), current.GetGeneration())); err != nil {
			return err
		}
		err = p.write(ctx, current, guard)
		if !apierrors.IsConflict(err) || attempt == maxWriteAttempts {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("执行时限到了，没有写: %w", ctx.Err())
		case <-time.After(conflictDelay):
		}
	}
}

// write 按刚读到的对象写一次补丁
func (p guardedPatch) write(ctx context.Context, current metav1.Object, guard command.WriteGuard) error {
	body, err := p.change(current)
	if err != nil {
		return err
	}
	meta := map[string]any{}
	if rv := current.GetResourceVersion(); rv != "" {
		meta["resourceVersion"] = rv
	}
	if marks := markerAnnotations(guard); marks != nil {
		meta["annotations"] = marks
	}
	if len(meta) > 0 {
		body["metadata"] = meta
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("执行时限到了，没有写: %w", err)
	}
	err = p.send(ctx, data)
	if err == nil || !maybeApplied(err) {
		return err
	}
	return p.verify(ctx, guard, err)
}

// sameAs 之后读到的必须还是这一个对象、设定也没变
func sameAs(o metav1.Object) *command.TargetExpect {
	g := o.GetGeneration()
	return &command.TargetExpect{UID: string(o.GetUID()), Generation: &g}
}

// movedError 核对不上的类别 → 错误；对得上（空串）为 nil
func movedError(code string) error {
	switch code {
	case command.CodeTargetReplaced:
		return fmt.Errorf("%w，没有写", sdk.ErrTargetReplaced)
	case command.CodeTargetChanged:
		return fmt.Errorf("%w，没有写", sdk.ErrTargetChanged)
	}
	return nil
}

// verify 写请求发出去了、没等到答复：回读对象，已记着这条指令就是写上了；看不到（或读不到）时说没法确认
func (p guardedPatch) verify(ctx context.Context, guard command.WriteGuard, cause error) error {
	vctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), verifyTimeout)
	defer cancel()
	current, err := p.read(vctx)
	if err == nil && guard.CommandID != "" && current.GetAnnotations()[commandIDAnnotation] == guard.CommandID {
		log.Info("写请求没等到答复，回读确认已经写上", "command", guard.CommandID)
		return nil
	}
	return fmt.Errorf("%w：写请求没等到答复，回读没看到它写上: %w", sdk.ErrWriteUnverified, cause)
}

// alreadyApplied 对象上记着的指令：就是这一条 → 已经写过；比这一条晚 → 这条来晚了，分不清写没写过（ErrWriteUnverified）
func alreadyApplied(current metav1.Object, guard command.WriteGuard) (bool, error) {
	marks := current.GetAnnotations()
	if guard.CommandID == "" || marks[commandIDAnnotation] == "" {
		return false, nil
	}
	if marks[commandIDAnnotation] == guard.CommandID {
		log.Info("这条指令已经写过，没有再写", "command", guard.CommandID, "object", current.GetNamespace()+"/"+current.GetName())
		return true, nil
	}
	last, err := time.Parse(time.RFC3339Nano, marks[commandIssuedAtAnnotation])
	if err != nil || guard.IssuedAt.IsZero() || !last.After(guard.IssuedAt) {
		return false, nil
	}
	return false, fmt.Errorf("%w：对象上记着更晚的指令，分不清这一条之前写没写过，没有写", sdk.ErrWriteUnverified)
}

// markerAnnotations 与改动一起写的标记；没有指令号时不写
func markerAnnotations(guard command.WriteGuard) map[string]string {
	if guard.CommandID == "" {
		return nil
	}
	marks := map[string]string{commandIDAnnotation: guard.CommandID}
	if !guard.IssuedAt.IsZero() {
		marks[commandIssuedAtAnnotation] = guard.IssuedAt.UTC().Format(time.RFC3339Nano)
	}
	return marks
}

// maybeApplied 写请求出的这个错，改动会不会其实已经落了。API Server 明确拒绝的（没权限、不合格、冲突、不存在……）没落；
// 连接都没建起来的没落；超时、连接断了、API Server 自己出错的分不清
func maybeApplied(err error) bool {
	var status apierrors.APIStatus
	if errors.As(err, &status) {
		return apierrors.IsTimeout(err) || apierrors.IsServerTimeout(err) || apierrors.IsInternalError(err) || status.Status().Code >= 500
	}
	var dial *net.OpError
	var dns *net.DNSError
	if errors.Is(err, syscall.ECONNREFUSED) || errors.As(err, &dns) || (errors.As(err, &dial) && dial.Op == "dial") {
		return false
	}
	return true
}

// workload 三种工作负载里这一个：Pod 模板的容器给 change 用
type workload struct {
	metav1.Object
	containers []corev1.Container
}

func (c *Client) readWorkload(ctx context.Context, kind, namespace, name string) (metav1.Object, error) {
	switch kind {
	case "Deployment":
		d, err := c.GetDeployment(ctx, namespace, name)
		if err != nil {
			return nil, err
		}
		return workload{d, d.Spec.Template.Spec.Containers}, nil
	case "StatefulSet":
		s, err := c.GetStatefulSet(ctx, namespace, name)
		if err != nil {
			return nil, err
		}
		return workload{s, s.Spec.Template.Spec.Containers}, nil
	case "DaemonSet":
		d, err := c.GetDaemonSet(ctx, namespace, name)
		if err != nil {
			return nil, err
		}
		return workload{d, d.Spec.Template.Spec.Containers}, nil
	}
	return nil, unsupportedKind(kind)
}

// writeWorkload 改一个工作负载：change 按它现在的容器给出补丁
func (c *Client) writeWorkload(ctx context.Context, kind, namespace, name string, guard command.WriteGuard, change func(containers []corev1.Container) (patchBody, error)) error {
	return guardedPatch{
		read:   func(ctx context.Context) (metav1.Object, error) { return c.readWorkload(ctx, kind, namespace, name) },
		change: func(current metav1.Object) (patchBody, error) { return change(current.(workload).containers) },
		send: func(ctx context.Context, patch []byte) error {
			return c.patchWorkload(ctx, kind, namespace, name, patch)
		},
	}.apply(ctx, guard)
}

// writeNodeSchedulable 封锁 / 解封节点
func (c *Client) writeNodeSchedulable(ctx context.Context, name string, guard command.WriteGuard, unschedulable bool) error {
	return guardedPatch{
		read: func(ctx context.Context) (metav1.Object, error) {
			n, err := c.GetNode(ctx, name)
			if err != nil {
				return nil, err
			}
			return n, nil
		},
		change: func(metav1.Object) (patchBody, error) {
			return patchBody{"spec": map[string]any{"unschedulable": unschedulable}}, nil
		},
		send: func(ctx context.Context, patch []byte) error {
			_, err := c.clientset.CoreV1().Nodes().Patch(ctx, name, types.StrategicMergePatchType, patch, metav1.PatchOptions{})
			return err
		},
	}.apply(ctx, guard)
}

// DeletePod 删一个 Pod。Pod 没法记标记（删了就没了）：指令建立之后才建的同名 Pod 不是当时看的那一个，不删
func (c *Client) DeletePod(ctx context.Context, namespace, name string, opts sdk.DeleteOptions, guard command.WriteGuard) error {
	pod, err := c.GetPod(ctx, namespace, name)
	if err != nil {
		return fmt.Errorf("删之前读 Pod 失败，没有删: %w", err)
	}
	// 建立时刻只到秒：同一秒里的按重建过算，不删
	if !guard.IssuedAt.IsZero() && !pod.CreationTimestamp.IsZero() && !pod.CreationTimestamp.Time.Before(guard.IssuedAt.Truncate(time.Second)) {
		return fmt.Errorf("%w：这个 Pod 建于指令下发之后，不是当时看的那一个，没有删", sdk.ErrTargetReplaced)
	}
	options := metav1.DeleteOptions{GracePeriodSeconds: opts.GracePeriodSeconds}
	if pod.UID != "" { // 只删刚读到的那一个：中间换成同名的另一个时 API Server 会拒
		options.Preconditions = &metav1.Preconditions{UID: &pod.UID}
	}
	err = c.clientset.CoreV1().Pods(namespace).Delete(ctx, name, options)
	if apierrors.IsConflict(err) {
		return fmt.Errorf("%w，没有删: %w", sdk.ErrTargetReplaced, err)
	}
	if err == nil || !maybeApplied(err) {
		return err
	}
	vctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), verifyTimeout)
	defer cancel()
	now, readErr := c.GetPod(vctx, namespace, name)
	if apierrors.IsNotFound(readErr) || (readErr == nil && (now.UID != pod.UID || now.DeletionTimestamp != nil)) {
		return nil // 已经没了、正在删，或已是另一个
	}
	return fmt.Errorf("%w：删 Pod 的请求没等到答复，它还在: %w", sdk.ErrWriteUnverified, err)
}
