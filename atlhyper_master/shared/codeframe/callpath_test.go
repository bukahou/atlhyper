package codeframe

import (
	"reflect"
	"strings"
	"testing"
)

// classesOf 「oolllo」→ 归属：o 自己的代码、l 库、g 生成的代码（归属里的第三种写法，按不是自己的算）
func classesOf(s string) []Class {
	out := make([]Class, 0, len(s))
	for _, c := range s {
		switch c {
		case 'o':
			out = append(out, Own)
		case 'l':
			out = append(out, Lib)
		default:
			out = append(out, "generated")
		}
	}
	return out
}

func TestSplitCallPath(t *testing.T) {
	step := func(frame, lib int) CallPathStep { return CallPathStep{Frame: frame, LibBefore: lib} }
	cases := []struct {
		name  string
		stack string
		at    int
		want  CallPath
	}{
		{"没有调用栈", "", -1, CallPath{Listed: []CallPathStep{}}},
		{"全是框架", "llll", -1, CallPath{Listed: []CallPathStep{}, RestLib: 4}},
		{"只有出错的那一层，外面 0 层", "o", 0, CallPath{Listed: []CallPathStep{step(0, 0)}}},
		{"出错的一层，外面 1 层框架", "ol", 0, CallPath{Listed: []CallPathStep{step(0, 0)}, RestLib: 1}},
		{"处理函数隔着路由被中间件一层层调：连着的两层 + 隔着框架调它的那一层，其余收起", "oollolloolll", 0,
			CallPath{Listed: []CallPathStep{step(0, 0), step(1, 0), step(4, 2)}, RestOwn: 2, RestLib: 5}},
		{"在库里抛出：往里的层数另说", "llol", -1, CallPath{Inner: 2, Listed: []CallPathStep{step(2, 0)}, RestLib: 1}},
		{"出错的那一层由定位给出（名单把它当成了库）", "lll", 0, CallPath{Listed: []CallPathStep{step(0, 0)}, RestLib: 2}},
		{"生成的代码不算自己的：断开，也不当成调它的那一层", "oggol", 0, CallPath{Listed: []CallPathStep{step(0, 0), step(3, 2)}, RestLib: 1}},
		{"自己的代码连着很多层：列到上限，不再跳着列", strings.Repeat("o", 8) + "lo", 0,
			CallPath{Listed: []CallPathStep{step(0, 0), step(1, 0), step(2, 0), step(3, 0), step(4, 0)}, RestOwn: 4, RestLib: 1}},
		{"下标越界时按不知道算", "lo", 9, CallPath{Inner: 1, Listed: []CallPathStep{step(1, 0)}}},
	}
	for _, c := range cases {
		if got := SplitCallPath(classesOf(c.stack), c.at); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s：\n得到 %+v\n期望 %+v", c.name, got, c.want)
		}
	}
}
