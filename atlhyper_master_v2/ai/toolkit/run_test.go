package toolkit

import (
	"context"
	"testing"
)

// 同一次调查里各次调用拿到同一份；没有 Run（入口没建）时每次新建
func TestRunShared(t *testing.T) {
	type key struct{}
	run := NewRun()
	made := 0
	create := func() any { made++; return &made }
	a := RunShared(WithInvocation(context.Background(), &Invocation{Run: run}), key{}, create)
	b := RunShared(WithInvocation(context.Background(), &Invocation{Run: run}), key{}, create)
	if a != b || made != 1 {
		t.Fatalf("同一次调查：%p %p 建了 %d 次", a, b, made)
	}
	RunShared(WithInvocation(context.Background(), &Invocation{}), key{}, create)
	RunShared(context.Background(), key{}, create)
	if made != 3 {
		t.Fatalf("没有 Run 时每次新建：%d", made)
	}
}

func TestRecordSplit(t *testing.T) {
	out, err := WithRecord("头部\n第 1 行代码", "头部")
	if err != nil {
		t.Fatal(err)
	}
	full, rec, ok := SplitRecord(out)
	if !ok || full != "头部\n第 1 行代码" || rec != "头部" {
		t.Fatalf("%q %q %v", full, rec, ok)
	}
	if _, _, ok := SplitRecord(`{"forModel":"x"}`); ok {
		t.Fatal("没有 record 的不算")
	}
	if _, _, ok := SplitRecord("普通文本"); ok {
		t.Fatal("普通文本不算")
	}
}
