package codehost

import (
	"container/list"
	"sync"
	"time"
)

// lru 进程内缓存：条数与总字节都有上限，超了先丢最久没用的（重启丢掉无妨：按内容寻址的结果随时可以再取）
type lru struct {
	mu                   sync.Mutex
	maxEntries, maxBytes int
	bytes                int
	order                *list.List
	items                map[string]*list.Element
}

type lruEntry struct {
	key     string
	val     any
	err     error // 只缓存 ErrNotFound 与 ErrTooLarge（按内容寻址的「没有」「太大」也不会变）
	size    int
	expires time.Time // 零值 = 不过期
}

func newLRU(maxEntries, maxBytes int) *lru {
	return &lru{maxEntries: maxEntries, maxBytes: maxBytes, order: list.New(), items: map[string]*list.Element{}}
}

func (c *lru) get(key string, now time.Time) (lruEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return lruEntry{}, false
	}
	e := el.Value.(*lruEntry)
	if !e.expires.IsZero() && now.After(e.expires) {
		c.remove(el)
		return lruEntry{}, false
	}
	c.order.MoveToFront(el)
	return *e, true
}

func (c *lru) put(e lruEntry) {
	if e.size > c.maxBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[e.key]; ok {
		c.remove(el)
	}
	c.items[e.key] = c.order.PushFront(&e)
	c.bytes += e.size
	for c.order.Len() > c.maxEntries || c.bytes > c.maxBytes {
		c.remove(c.order.Back())
	}
}

func (c *lru) remove(el *list.Element) {
	e := el.Value.(*lruEntry)
	c.order.Remove(el)
	delete(c.items, e.key)
	c.bytes -= e.size
}

func (c *lru) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}
