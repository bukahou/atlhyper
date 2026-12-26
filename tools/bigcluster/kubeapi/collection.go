// Package kubeapi 一个假的 K8s 列表接口：照真的 API server 回列表（JSON 或 protobuf 按请求头给，超过 128 KB 用 gzip 压），
// 并数每个地址被要了几次、给了多少字节。只有 Agent 读的那些列表，不支持 watch 与写。
package kubeapi

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"sync"

	"k8s.io/apimachinery/pkg/runtime"
)

// object client-go 的内建类型都有这两样
type object interface {
	runtime.Object
	Marshal() ([]byte, error)
}

// collection 一类对象编码好的样子：每个对象各存一段，列表是把它们接起来，改了哪个只重编哪个
type collection struct {
	apiVersion, listKind string

	mu    sync.RWMutex
	json  [][]byte
	proto [][]byte
}

func newCollection[T object](apiVersion, listKind string, items []T) *collection {
	c := &collection{apiVersion: apiVersion, listKind: listKind}
	c.replace(asObjects(items))
	return c
}

func asObjects[T object](items []T) []object {
	out := make([]object, len(items))
	for i, item := range items {
		out[i] = item
	}
	return out
}

func (c *collection) replace(items []object) {
	js, pb := make([][]byte, len(items)), make([][]byte, len(items))
	for i, item := range items {
		js[i], pb[i] = encode(item)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.json, c.proto = js, pb
}

func (c *collection) set(i int, item object) {
	js, pb := encode(item)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.json[i], c.proto[i] = js, pb
}

func encode(item object) (js, pb []byte) {
	js, err := json.Marshal(item)
	if err != nil {
		panic(fmt.Sprintf("编码 %T: %v", item, err))
	}
	if pb, err = item.Marshal(); err != nil {
		panic(fmt.Sprintf("编码 %T: %v", item, err))
	}
	return js, pb
}

// size 有几个、JSON 与 protobuf 各多大
func (c *collection) size() (items, jsonBytes, protoBytes int) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for i := range c.json {
		jsonBytes += len(c.json[i])
		protoBytes += len(c.proto[i])
	}
	return len(c.json), jsonBytes, protoBytes
}

// parts 列表响应的各段（JSON）；对象之间补逗号
func (c *collection) jsonParts() [][]byte {
	c.mu.RLock()
	defer c.mu.RUnlock()
	parts := make([][]byte, 0, 2*len(c.json)+2)
	parts = append(parts, fmt.Appendf(nil, `{"kind":%q,"apiVersion":%q,"metadata":{"resourceVersion":"1000000"},"items":[`, c.listKind, c.apiVersion))
	for i, item := range c.json {
		if i > 0 {
			parts = append(parts, []byte{','})
		}
		parts = append(parts, item)
	}
	return append(parts, []byte("]}\n"))
}

// protoParts 同一份列表的 protobuf：K8s 的信封（魔数 + runtime.Unknown）里装着列表消息（1 = 元数据，2 = 各对象）
func (c *collection) protoParts() [][]byte {
	c.mu.RLock()
	defer c.mu.RUnlock()
	body := make([][]byte, 0, 2*len(c.proto)+1)
	total := 0
	add := func(b []byte) { body = append(body, b); total += len(b) }
	listMeta := field(nil, 2, []byte("1000000"))
	add(field(nil, 1, listMeta))
	for _, item := range c.proto {
		add(binary.AppendUvarint([]byte{2<<3 | 2}, uint64(len(item))))
		add(item)
	}
	typeMeta := field(field(nil, 1, []byte(c.apiVersion)), 2, []byte(c.listKind))
	head := field([]byte("k8s\x00"), 1, typeMeta)
	head = binary.AppendUvarint(append(head, 2<<3|2), uint64(total))
	return append([][]byte{head}, body...)
}

// field 一个长度前缀的 protobuf 字段
func field(dst []byte, number byte, value []byte) []byte {
	dst = binary.AppendUvarint(append(dst, number<<3|2), uint64(len(value)))
	return append(dst, value...)
}
