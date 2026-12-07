package cache

import (
	"strings"
	"sync"
	"time"
)

type cacheItem struct {
	value      interface{}
	expiration int64
}

type MemoryCache struct {
	items sync.Map
}

var GlobalCache = NewMemoryCache()

func NewMemoryCache() *MemoryCache {
	return &MemoryCache{}
}

func (c *MemoryCache) Set(key string, value interface{}, duration time.Duration) {
	c.items.Store(key, cacheItem{
		value:      value,
		expiration: time.Now().Add(duration).UnixNano(),
	})
}

func (c *MemoryCache) Get(key string) (interface{}, bool) {
	raw, ok := c.items.Load(key)
	if !ok {
		return nil, false
	}

	item := raw.(cacheItem)
	if time.Now().UnixNano() > item.expiration {
		c.items.Delete(key)
		return nil, false
	}

	return item.value, true
}

func (c *MemoryCache) Delete(key string) {
	c.items.Delete(key)
}

// DeletePrefix menghapus seluruh entri yang kuncinya diawali prefix.
// Dipakai saat invalidasi cache karena kunci cache sering mengandung
// parameter kueri yang nilainya tidak dapat diprediksi.
func (c *MemoryCache) DeletePrefix(prefix string) int {
	removed := 0
	c.items.Range(func(key, _ interface{}) bool {
		if k, ok := key.(string); ok && strings.HasPrefix(k, prefix) {
			c.items.Delete(key)
			removed++
		}
		return true
	})
	return removed
}

// Snapshot mengembalikan salinan seluruh kunci yang saat ini tersimpan.
func (c *MemoryCache) Snapshot() []string {
	keys := make([]string, 0, 32)
	c.items.Range(func(key, _ interface{}) bool {
		if k, ok := key.(string); ok {
			keys = append(keys, k)
		}
		return true
	})
	return keys
}
