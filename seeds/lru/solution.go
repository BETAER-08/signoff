package lru

import (
	"container/list"
	"errors"
	"sync"
)

var ErrCapacity = errors.New("lru: capacity must be positive")

type entry struct {
	key   string
	value int
}

type Cache struct {
	mu     sync.Mutex
	cap    int
	ll     *list.List
	items  map[string]*list.Element
	hits   int
	misses int
}

func New(capacity int) (*Cache, error) {
	if capacity <= 0 {
		return nil, ErrCapacity
	}
	return &Cache{
		cap:   capacity,
		ll:    list.New(),
		items: make(map[string]*list.Element, capacity),
	}, nil
}

func (c *Cache) Get(key string) (int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		c.misses++
		return 0, false
	}
	c.ll.MoveToFront(el)
	c.hits++
	return el.Value.(*entry).value, true
}

func (c *Cache) Put(key string, value int) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, found := c.items[key]; found {
		el.Value.(*entry).value = value
		c.ll.MoveToFront(el)
		return "", false
	}
	c.items[key] = c.ll.PushFront(&entry{key: key, value: value})
	if c.ll.Len() > c.cap {
		oldest := c.ll.Back()
		c.ll.Remove(oldest)
		k := oldest.Value.(*entry).key
		delete(c.items, k)
		return k, true
	}
	return "", false
}

func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ll.Len()
}

func (c *Cache) keysLocked() []string {
	keys := make([]string, 0, c.ll.Len())
	for el := c.ll.Front(); el != nil; el = el.Next() {
		keys = append(keys, el.Value.(*entry).key)
	}
	return keys
}

func (c *Cache) Keys() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.keysLocked()
}

func (c *Cache) Oldest() (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	keys := c.keysLocked()
	if len(keys) == 0 {
		return "", false
	}
	return keys[len(keys)-1], true
}

func (c *Cache) Stats() (int, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hits, c.misses
}

func (c *Cache) HitRate() float64 {
	hits, misses := c.Stats()
	total := hits + misses
	if total == 0 {
		return 0
	}
	return float64(hits) / float64(total)
}
