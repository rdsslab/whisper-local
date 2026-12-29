package cache

import (
	"sync"
	"time"

	"github.com/rdsslab/whisper-local/pkg/whisper"
)

// CacheItem represents a stored transcription record
type CacheItem struct {
	Text      string
	Language  string
	Duration  float64
	Model     string
	Segments  []whisper.Segment
	CreatedAt time.Time
}

// Cache holds transcription records in RAM, protecting them via sync.RWMutex
type Cache struct {
	mu    sync.RWMutex
	items map[string]CacheItem
	ttl   time.Duration
	hits  int64
	miss  int64
}

// GlobalCache is the runtime shared instance of the transcription cache
var GlobalCache *Cache

// Init initializes the cache and runs the background cleanup daemon
func Init(ttlSeconds int) {
	GlobalCache = &Cache{
		items: make(map[string]CacheItem),
		ttl:   time.Duration(ttlSeconds) * time.Second,
	}
	go GlobalCache.sweepLoop(1 * time.Minute)
}

// Get attempts to retrieve an item from the cache.
// Returns CacheItem and true if found and not expired, else returns false.
func (c *Cache) Get(hash string) (CacheItem, bool) {
	c.mu.Lock() // Using Lock to update hits/misses statistics
	defer c.mu.Unlock()

	item, exists := c.items[hash]
	if !exists {
		c.miss++
		return CacheItem{}, false
	}

	if time.Since(item.CreatedAt) > c.ttl {
		// Expired item. Remove it and count as miss
		delete(c.items, hash)
		c.miss++
		return CacheItem{}, false
	}

	c.hits++
	return item, true
}

// Set stores a new entry into the cache
func (c *Cache) Set(hash, text, language string, duration float64, model string, segments []whisper.Segment) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.items[hash] = CacheItem{
		Text:      text,
		Language:  language,
		Duration:  duration,
		Model:     model,
		Segments:  segments,
		CreatedAt: time.Now(),
	}
}

// GetStats returns (hits, misses, total items currently in cache)
func (c *Cache) GetStats() (int64, int64, int) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.hits, c.miss, len(c.items)
}

func (c *Cache) sweepLoop(interval time.Duration) {
	ticker := time.NewTicker(interval)
	for range ticker.C {
		c.sweep()
	}
}

func (c *Cache) sweep() {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	for k, v := range c.items {
		if now.Sub(v.CreatedAt) > c.ttl {
			delete(c.items, k)
		}
	}
}
