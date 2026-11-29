package main

import (
	"encoding/json"
	"os"
	"strconv"
	"sync"

	"github.com/fasthttp/router"
	"github.com/valyala/fasthttp"
)

func writeJSON(ctx *fasthttp.RequestCtx, v any) {
	ctx.SetContentType("application/json")
	b, _ := json.Marshal(v)
	ctx.SetBody(b)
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
// responses (fasthttp handlers run on many goroutines at once). One arbitrary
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
	r := router.New()

	r.GET("/plaintext", func(ctx *fasthttp.RequestCtx) {
		ctx.SetContentType("text/plain; charset=utf-8")
		ctx.SetBodyString("Hello, World!")
	})
	r.GET("/json", func(ctx *fasthttp.RequestCtx) {
		writeJSON(ctx, map[string]string{"message": "Hello, World!"})
	})
	r.GET("/query", func(ctx *fasthttp.RequestCtx) {
		age, _ := strconv.Atoi(string(ctx.QueryArgs().Peek("age")))
		writeJSON(ctx, map[string]any{"name": string(ctx.QueryArgs().Peek("name")), "age": age})
	})
	r.GET("/route/{id}", func(ctx *fasthttp.RequestCtx) {
		id, _ := strconv.Atoi(ctx.UserValue("id").(string))
		writeJSON(ctx, map[string]int{"id": id})
	})
	r.POST("/json", func(ctx *fasthttp.RequestCtx) {
		var in struct {
			Name   string `json:"name"`
			Values []int  `json:"values"`
		}
		if err := json.Unmarshal(ctx.PostBody(), &in); err != nil {
			ctx.Error(err.Error(), fasthttp.StatusBadRequest)
			return
		}
		sum := 0
		for _, v := range in.Values {
			sum += v
		}
		writeJSON(ctx, map[string]any{"name": in.Name, "count": len(in.Values), "sum": sum})
	})
	r.GET("/headers", func(ctx *fasthttp.RequestCtx) {
		id := string(ctx.Request.Header.Peek("X-Bench-Id"))
		ctx.Response.Header.Set("X-Echo-Id", id)
		writeJSON(ctx, map[string]string{"id": id, "name": string(ctx.Request.Header.Peek("X-Bench-Name"))})
	})

	r.GET("/cached-plaintext", func(ctx *fasthttp.RequestCtx) {
		ctx.SetContentType("text/plain; charset=utf-8")
		ctx.SetBodyString(cachedPlaintext)
	})

	r.GET("/cached-query", func(ctx *fasthttp.RequestCtx) {
		name := string(ctx.QueryArgs().Peek("name"))
		age, _ := strconv.Atoi(string(ctx.QueryArgs().Peek("age")))
		key := queryKey{name: name, age: age}
		if body, ok := queryCache.get(key); ok {
			ctx.SetContentType("application/json")
			ctx.SetBody(body)
			return
		}
		// Miss: build the response exactly like /query does, keep it, then replay it.
		body, _ := json.Marshal(map[string]any{"name": name, "age": age})
		queryCache.put(key, body)
		ctx.SetContentType("application/json")
		ctx.SetBody(body)
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	_ = fasthttp.ListenAndServe(":"+port, r.Handler)
}
