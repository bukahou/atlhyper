package codeframe

// maxListed 调用经过最多先列几层
const maxListed = 5

// CallPath 调用栈怎么分主次：先列出错的那一条线，其余收起来只给层数。只按位置分，⛔ 不看包名与函数名：
// 从出错的那一层往外，连着的自己的代码都列；再往外隔着框架调它的那一层自己的代码也列一层（说得出是从哪进来的）；其余收起
type CallPath struct {
	// Inner 出错的那一层往里还有几层（在框架和标准库里才真正抛出）
	Inner int `json:"inner"`
	// Listed 先列的几层（从出错的那一层往外）；栈里没有自己的代码时为空
	Listed []CallPathStep `json:"listed"`
	// RestOwn / RestLib 再往外收起的几层里，自己的代码与其余（框架、标准库、生成的代码）各几层；
	// 没有自己的代码时整个栈都算在 RestLib 里
	RestOwn int `json:"restOwn"`
	RestLib int `json:"restLib"`
}

// CallPathStep 先列的一层
type CallPathStep struct {
	// Frame 帧在栈里的下标（从 0 起）
	Frame int `json:"frame"`
	// LibBefore 与上一层之间隔着几层框架、标准库或生成的代码
	LibBefore int `json:"libBefore"`
}

// SplitCallPath classes 是从里往外每一帧的归属，at 是出错的那一层的下标（不知道时传负数：取第一帧自己的代码）
func SplitCallPath(classes []Class, at int) CallPath {
	out := CallPath{Listed: []CallPathStep{}}
	if at < 0 || at >= len(classes) {
		at = nextOwn(classes, 0)
	}
	if at < 0 {
		out.RestLib = len(classes)
		return out
	}
	out.Inner = at
	last := at
	out.Listed = append(out.Listed, CallPathStep{Frame: at})
	for last+1 < len(classes) && classes[last+1] == Own && len(out.Listed) < maxListed {
		last++
		out.Listed = append(out.Listed, CallPathStep{Frame: last})
	}
	// 连着的自己的代码还没列完（到了上限）时不再跳着列外面的
	if last+1 < len(classes) && classes[last+1] != Own && len(out.Listed) < maxListed {
		if next := nextOwn(classes, last+1); next >= 0 {
			out.Listed = append(out.Listed, CallPathStep{Frame: next, LibBefore: next - last - 1})
			last = next
		}
	}
	for _, c := range classes[last+1:] {
		if c == Own {
			out.RestOwn++
		} else {
			out.RestLib++
		}
	}
	return out
}

// nextOwn 从 from 起第一帧自己的代码；没有为 -1
func nextOwn(classes []Class, from int) int {
	for i := from; i < len(classes); i++ {
		if classes[i] == Own {
			return i
		}
	}
	return -1
}
