package sdk

import "errors"

var (
	// ErrWriteUnverified 写没写上分不清（请求没等到答复、回读确认不了，或对象上记着更晚的指令）：没有再写，要人去看
	ErrWriteUnverified = errors.New("没法确认写没写上")
	// ErrTargetReplaced 对象已被删掉、又建了同名的，不是指令要动的那一个：没有写
	ErrTargetReplaced = errors.New("对象已被删掉重建")
	// ErrTargetChanged 对象的设定不是指令期望的样子，或在核对与写入之间被别处改过：没有写
	ErrTargetChanged = errors.New("对象的设定被别处改过")
	// ErrSidecarNotEditable 要改的容器是 sidecar（写在初始化容器里）：现在只能改主容器，没有写
	ErrSidecarNotEditable = errors.New("sidecar 还不能在这里改")
)
