package toolkit

// Effect 工具对外界的影响。只在工具定义上标这一处：各通道让不让用、对外入口的只读标注都从它取
type Effect string

const (
	EffectRead  Effect = "read"  // 只读（不标时的默认值）
	EffectWrite Effect = "write" // 会改动状态或产生费用
)

// Effect 工具的影响（只读 / 写 / 破坏性）
func (t *Tool) Effect() Effect { return t.effect }

// ChatOnly 是不是只给对话用
func (t *Tool) ChatOnly() bool { return t.chatOnly }
