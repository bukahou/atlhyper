package command

// 写指令在对象自己的注解上留下的标记（与改动同一次写入）：Agent 写、按它认「这条写没写过」；
// Master 从快照里读，按它认「方案的指令写过之后，对象又被别的指令写过没有」
const (
	// AnnotationCommandID 最近一次改这个对象的指令号
	AnnotationCommandID = "atlhyper.io/command-id"
	// AnnotationCommandIssuedAt 那条指令建立的时刻（RFC 3339，带小数秒）
	AnnotationCommandIssuedAt = "atlhyper.io/command-issued-at"
)
