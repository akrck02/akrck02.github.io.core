package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"

	"github.com/akrck02/akrck02.github.io.core/sdk/logger"
)

// ProjectsCache serves the marshaled /api/projects payload with a
// stale-while-revalidate policy: once warm it always answers instantly from
// memory, and refreshes in the background when the entry is older than ttl.
// This shields the read-only API from a per-request DB read and lets it pick up
// CLI-side writes within ttl.
type ProjectsCache struct {
	render func() ([]byte, string, error)
	ttl    time.Duration
	now    func() time.Time

	mu         sync.Mutex
	body       []byte
	etag       string
	at         time.Time
	refreshing bool
}

// NewProjectsCache wraps a Projects service with a TTL cache.
func NewProjectsCache(p *Projects, ttl time.Duration) *ProjectsCache {
	return newProjectsCache(renderer(p), ttl, time.Now)
}

// newProjectsCache is the injectable constructor used by tests.
func newProjectsCache(render func() ([]byte, string, error), ttl time.Duration, now func() time.Time) *ProjectsCache {
	return &ProjectsCache{render: render, ttl: ttl, now: now}
}

// renderer marshals the index and computes its ETag.
func renderer(p *Projects) func() ([]byte, string, error) {
	return func() ([]byte, string, error) {
		index, err := p.Index()
		if err != nil {
			return nil, "", err
		}
		body, err := json.Marshal(index)
		if err != nil {
			return nil, "", err
		}
		sum := sha256.Sum256(body)
		return body, `"` + hex.EncodeToString(sum[:]) + `"`, nil
	}
}

// Get returns the payload and its ETag. The first call renders synchronously;
// later calls serve the cached copy and kick off a background refresh once stale.
func (c *ProjectsCache) Get() ([]byte, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.body == nil {
		body, etag, err := c.render()
		if err != nil {
			return nil, "", err
		}
		c.body, c.etag, c.at = body, etag, c.now()
		return c.body, c.etag, nil
	}

	if c.now().Sub(c.at) > c.ttl && !c.refreshing {
		c.refreshing = true
		go c.refresh()
	}
	return c.body, c.etag, nil
}

func (c *ProjectsCache) refresh() {
	body, etag, err := c.render()

	c.mu.Lock()
	defer c.mu.Unlock()
	c.refreshing = false
	if err != nil {
		// Keep serving the last good copy; log and try again next request.
		logger.Warning("projects cache refresh failed:", err)
		return
	}
	c.body, c.etag, c.at = body, etag, c.now()
}
