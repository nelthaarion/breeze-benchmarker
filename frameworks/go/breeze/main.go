package main

import (
	"encoding/json"
	"hash/maphash"
	"log"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/nelthaarion/breeze/v2"
)

type createJSONInput struct {
	Name   string `json:"name"`
	Values []int  `json:"values"`
}

// cachedPlaintext is the complete plaintext payload, prepared once before the
// server accepts requests and kept in memory for the life of the process. The
// /cached-plaintext handler only hands this prepared response to Breeze's
// Inline execution path: no per-request generation, no I/O.
var cachedPlaintext = "Hello, World!"

// queryKey covers every input the /cached-query response depends on: the exact
// name and the parsed age, the same two parameters /query reads. Two requests
// with the same key always have the same answer, so an entry can be replayed.
type queryKey struct {
	name string
	age  int
}

// responseCache is a bounded, thread-safe cache of complete serialized JSON
// responses, sharded like Breeze's own ETagCache middleware: 32 shards chosen
// by hash so the per-core gnet event loops running Inline handlers do not
// queue on one lock, each shard bounded at 256 entries (8192 in all; one
// arbitrary entry is evicted when a shard fills, which only ever happens
// under audit/probe traffic far above the 256-key benchmark working set).
// Handlers registered with Router.Handle run Inline on the event loops, so
// the cache is shared by many goroutines at once; the critical sections are
// pure in-memory map operations with no syscall, which is Inline-safe.
type responseCache struct {
	seed   maphash.Seed
	shards [32]cacheShard
}

type cacheShard struct {
	mu sync.RWMutex
	m  map[queryKey][]byte
}

var queryCache = newResponseCache()

func newResponseCache() *responseCache {
	c := &responseCache{seed: maphash.MakeSeed()}
	for i := range c.shards {
		c.shards[i].m = make(map[queryKey][]byte)
	}
	return c
}

func (c *responseCache) get(k queryKey) ([]byte, bool) {
	s := &c.shards[maphash.String(c.seed, k.name)%uint64(len(c.shards))]
	s.mu.RLock()
	v, ok := s.m[k]
	s.mu.RUnlock()
	return v, ok
}

func (c *responseCache) put(k queryKey, body []byte) {
	s := &c.shards[maphash.String(c.seed, k.name)%uint64(len(c.shards))]
	s.mu.Lock()
	if len(s.m) >= 256 {
		for old := range s.m { // bound the cache: drop one entry
			delete(s.m, old)
			break
		}
	}
	s.m[k] = body
	s.mu.Unlock()
}

func main() {
	router := breeze.NewRouter()

	// /plaintext stays on the Worker Pool on purpose: it is the original,
	// non-cached plaintext workload and must keep its blocking dispatch
	// (Router.HandleBlocking) rather than follow the Inline execution
	// path the cached routes measure.
	router.HandleBlocking(breeze.GET, "/plaintext", func(ctx *breeze.Context) error {
		return ctx.WriteString("Hello, World!")
	})

	router.HandleBlocking(breeze.GET, "/json", func(ctx *breeze.Context) error {
		return ctx.JSON(map[string]any{"message": "Hello, World!"})
	})

	router.HandleBlocking(breeze.GET, "/query", func(ctx *breeze.Context) error {
		age, _ := strconv.Atoi(ctx.Query("age"))
		return ctx.JSON(map[string]any{
			"name": ctx.Query("name"),
			"age":  age,
		})
	})

	router.HandleBlocking(breeze.GET, "/route/:id", func(ctx *breeze.Context) error {
		id, _ := strconv.Atoi(ctx.Param("id"))
		return ctx.JSON(map[string]any{"id": id})
	})

	router.HandleBlocking(breeze.POST, "/json", func(ctx *breeze.Context) error {
		var in createJSONInput
		if err := ctx.Bind(&in); err != nil {
			// Breeze.Bind has already written the 400/422 response.
			return nil
		}

		sum := 0
		for _, v := range in.Values {
			sum += v
		}
		return ctx.JSON(map[string]any{
			"name":  in.Name,
			"count": len(in.Values),
			"sum":   sum,
		})
	})

	router.HandleBlocking(breeze.GET, "/headers", func(ctx *breeze.Context) error {
		// Breeze stores parsed request header names in lowercase.
		// Clone the value because SetZeroCopyHeaders makes request-header
		// strings valid only until this handler returns.
		id := strings.Clone(ctx.Req.Header["x-bench-id"])
		name := ctx.Req.Header["x-bench-name"]

		if err := ctx.JSON(map[string]any{"id": id, "name": name}); err != nil {
			return err
		}
		// Set after JSON so the header is added to the response already built
		// by Context.JSON.
		ctx.SetHeader("X-Echo-Id", id)
		return nil
	})

	// Cached routes. Both are registered with Router.Handle, Breeze's Inline
	// execution path: the whole middleware chain runs on the gnet event loop
	// that read the request and the response goes out with a direct write
	// (see Breeze.SetInlineExecution). HandleBlocking is deliberately NOT
	// used here, in contrast to /plaintext above: the cached handlers are
	// pure in-memory work, exactly what Inline execution is for.
	router.Handle(breeze.GET, "/cached-plaintext", func(ctx *breeze.Context) error {
		// WriteString copies the prepared payload into the reusable per-context
		// body buffer and takes the pre-rendered text/plain fast path.
		return ctx.WriteString(cachedPlaintext)
	})

	router.Handle(breeze.GET, "/cached-query", func(ctx *breeze.Context) error {
		name := ctx.Query("name")
		age, _ := strconv.Atoi(ctx.Query("age"))
		key := queryKey{name: name, age: age}

		if body, ok := queryCache.get(key); ok {
			// Hit: replay the cached serialized JSON verbatim. json.RawMessage
			// satisfies the JSON encoder's Marshaler interface, so the cached
			// bytes are emitted as-is with the application/json fast path.
			return ctx.JSON(json.RawMessage(body))
		}

		// Miss: build the response exactly like /query does.
		if err := ctx.JSON(map[string]any{"name": name, "age": age}); err != nil {
			return err
		}
		// Cache the complete serialized response. ctx.Res.Body aliases the
		// context's reusable buffer, so it must be copied before it is stored;
		// with SetZeroCopyHeaders the request's strings are views into the
		// connection's read buffer, valid only until this handler returns, so
		// the key's name must be owned memory before it is stored.
		body := append([]byte(nil), ctx.Res.Body...)
		key.name = strings.Clone(name)
		queryCache.put(key, body)
		return nil
	})

	pool := breeze.NewEventLoopWorkerPool(runtime.NumCPU())
	app := breeze.New(router, pool)

	// Requested performance settings. Configure both before Run.
	app.SetZeroCopyHeaders(true)
	app.SetPollYield(breeze.PollYieldNever)
	// Inline execution is Breeze's default; restated here because the cached
	// routes depend on it (their handlers must not be dispatched to the pool).
	app.SetInlineExecution(true)

	port := 8080
	if raw := os.Getenv("PORT"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 || parsed > 65535 {
			log.Fatalf("invalid PORT %q", raw)
		}
		port = parsed
	}

	if err := app.Run(port, true); err != nil {
		log.Fatalf("Breeze server: %v", err)
	}
}
