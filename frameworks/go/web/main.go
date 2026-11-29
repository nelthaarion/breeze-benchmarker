package main

import (
	"encoding/json"
	"io"
	"net/url"
	"os"
	"strconv"
	"sync"

	"git.urbach.dev/go/web"
)

func writeJSON(ctx web.Context, v any) error {
	ctx.Response().SetHeader("Content-Type", "application/json")
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return ctx.Bytes(b)
}

// cachedPlaintext is prepared before the server starts and kept in memory for
// the life of the process; the /cached-plaintext handler only replays it.
var cachedPlaintext = "Hello, World!"

// queryKey covers every input the /cached-query response depends on: the exact
// name and the parsed age, the same two parameters /query reads.
type queryKey struct {
	name string
	age  int
}

// responseCache is a bounded, thread-safe cache of complete serialized JSON
// responses (web handlers run on many goroutines at once). One arbitrary
// entry is evicted when the capacity is reached, which keeps memory bounded;
// the benchmark's ~256-key working set never reaches it.
type responseCache struct {
	mu  sync.RWMutex
	m   map[queryKey][]byte
	cap int
}

var queryCache = &responseCache{m: make(map[queryKey][]byte), cap: 8192}

func (c *responseCache) get(k queryKey) ([]byte, bool) {
	c.mu.RLock()
	v, ok := c.m[k]
	c.mu.RUnlock()
	return v, ok
}

func (c *responseCache) put(k queryKey, body []byte) {
	c.mu.Lock()
	if len(c.m) >= c.cap {
		for old := range c.m { // bound the cache: drop one entry
			delete(c.m, old)
			break
		}
	}
	c.m[k] = body
	c.mu.Unlock()
}

func main() {
	server := web.NewServer()

	server.Get("/plaintext", func(ctx web.Context) error {
		ctx.Response().SetHeader("Content-Type", "text/plain; charset=utf-8")
		return ctx.String("Hello, World!")
	})
	server.Get("/json", func(ctx web.Context) error {
		return writeJSON(ctx, map[string]string{"message": "Hello, World!"})
	})
	server.Get("/query", func(ctx web.Context) error {
		query := ctx.Request().Query()
		rawAge, _ := url.QueryUnescape(query.Param("age"))
		age, _ := strconv.Atoi(rawAge)
		name, _ := url.QueryUnescape(query.Param("name"))
		return writeJSON(ctx, map[string]any{"name": name, "age": age})
	})
	server.Get("/route/:id", func(ctx web.Context) error {
		id, _ := strconv.Atoi(ctx.Request().Param("id"))
		return writeJSON(ctx, map[string]int{"id": id})
	})
	server.Router().Add("POST", "/json", func(ctx web.Context) error {
		var in struct {
			Name   string `json:"name"`
			Values []int  `json:"values"`
		}
		// The pinned framework reader must not be asked to read beyond the body.
		req := ctx.Request()
		size, err := strconv.Atoi(req.Header("Content-Length"))
		if err != nil || size <= 0 || size > 1<<20 {
			ctx.Response().SetStatus(400)
			return ctx.String("")
		}
		body := make([]byte, size)
		if _, err := io.ReadFull(req, body); err != nil {
			ctx.Response().SetStatus(400)
			return ctx.String("")
		}
		if err := json.Unmarshal(body, &in); err != nil {
			ctx.Response().SetStatus(400)
			return ctx.String("")
		}
		sum := 0
		for _, v := range in.Values {
			sum += v
		}
		return writeJSON(ctx, map[string]any{"name": in.Name, "count": len(in.Values), "sum": sum})
	})
	server.Get("/headers", func(ctx web.Context) error {
		id := ctx.Request().Header("X-Bench-Id")
		ctx.Response().SetHeader("X-Echo-Id", id)
		return writeJSON(ctx, map[string]string{"id": id, "name": ctx.Request().Header("X-Bench-Name")})
	})

	server.Get("/cached-plaintext", func(ctx web.Context) error {
		ctx.Response().SetHeader("Content-Type", "text/plain; charset=utf-8")
		return ctx.String(cachedPlaintext)
	})

	server.Get("/cached-query", func(ctx web.Context) error {
		query := ctx.Request().Query()
		rawName, _ := url.QueryUnescape(query.Param("name"))
		rawAge, _ := url.QueryUnescape(query.Param("age"))
		age, _ := strconv.Atoi(rawAge)
		key := queryKey{name: rawName, age: age}
		if body, ok := queryCache.get(key); ok {
			ctx.Response().SetHeader("Content-Type", "application/json")
			return ctx.Bytes(body)
		}
		// Miss: build the response exactly like /query does, keep it, then replay it.
		body, err := json.Marshal(map[string]any{"name": rawName, "age": age})
		if err != nil {
			return err
		}
		queryCache.put(key, body)
		ctx.Response().SetHeader("Content-Type", "application/json")
		return ctx.Bytes(body)
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	server.Run(":" + port)
}
