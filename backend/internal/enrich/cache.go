package enrich

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	// foundTTL and missTTL bound how long an inference is reused before it is retried.
	foundTTL = 90 * 24 * time.Hour
	missTTL  = 7 * 24 * time.Hour
)

// Result is the inferred genres of one artist and where they came from; empty Genres records a miss.
type Result struct {
	Name      string    `json:"name"`
	Genres    []string  `json:"genres"`
	Source    string    `json:"source"`
	CheckedAt time.Time `json:"checkedAt"`
}

func (r Result) fresh(now time.Time) bool {
	ttl := missTTL
	if len(r.Genres) > 0 {
		ttl = foundTTL
	}
	return now.Sub(r.CheckedAt) < ttl
}

// Cache persists inferences to a JSON file so external lookups survive restarts. An empty path keeps it in memory.
type Cache struct {
	path string
	mu   sync.Mutex
	data map[string]Result // Spotify artist ID -> result
}

func OpenCache(path string) (*Cache, error) {
	c := &Cache{path: path, data: map[string]Result{}}
	if path == "" {
		return c, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &c.data); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Cache) Get(id string) (Result, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.data[id]
	if !ok || !r.fresh(time.Now()) {
		return Result{}, false
	}
	return r, true
}

func (c *Cache) Put(id string, r Result) {
	c.mu.Lock()
	c.data[id] = r
	c.mu.Unlock()
}

// Save writes the cache atomically.
func (c *Cache) Save() error {
	if c.path == "" {
		return nil
	}
	c.mu.Lock()
	b, err := json.Marshal(c.data)
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}
