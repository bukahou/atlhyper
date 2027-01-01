package codehost

import (
	"context"
	"errors"
	"testing"
)

// 套着的上限：里面一层用掉的同时记进外面一层；哪一层到了都不再发；超了的那一次不算进任何一层
func TestCallBudget_Nested(t *testing.T) {
	outer := NewCallBudget(3)
	run := WithSharedBudget(context.Background(), outer)

	first := WithCallBudget(run, 2)
	for i := 0; i < 2; i++ {
		if err := takeCall(first); err != nil {
			t.Fatalf("第 %d 次：%v", i+1, err)
		}
	}
	if err := takeCall(first); !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("里面一层到了：%v", err)
	}
	if outer.Used() != 2 || CallsUsed(first) != 2 {
		t.Fatalf("超了的那一次不算：外面 %d 里面 %d", outer.Used(), CallsUsed(first))
	}

	second := WithCallBudget(run, 2) // 下一次工具调用：自己的一层是新的，外面那一层共用
	if err := takeCall(second); err != nil {
		t.Fatalf("外面还剩 1 次：%v", err)
	}
	if err := takeCall(second); !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("外面一层到了：%v", err)
	}
	if !outer.Exhausted() || CallsUsed(second) != 1 {
		t.Fatalf("外面 %d 里面 %d", outer.Used(), CallsUsed(second))
	}
	// 阳性对照：没有上限的 ctx 照常
	if err := takeCall(context.Background()); err != nil {
		t.Fatal(err)
	}
	// 共用的那一份直接用（不套一层）也记
	if err := takeCall(run); !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("直接用外面一层：%v", err)
	}
}
