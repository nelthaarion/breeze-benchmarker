package main

import (
	"encoding/json"
	"log"
	"os"
	"strconv"
	"sync"

	"github.com/gofiber/fiber/v3"
)

type createJSONInput struct {
	Name   string `json:"name"`
	Values []int  `json:"values"`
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
// responses (fiber handlers run on many goroutines at once). One arbitrary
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
	app := fiber.New()

	app.Get("/plaintext", func(c fiber.Ctx) error {
		return c.SendString("Hello, World!")
	})

	app.Get("/json", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{
			"message": "Hello, World!",
		})
	})

	app.Get("/query", func(c fiber.Ctx) error {
		age, _ := strconv.Atoi(c.Query("age"))

		return c.JSON(fiber.Map{
			"name": c.Query("name"),
			"age":  age,
		})
	})

	app.Get("/route/:id", func(c fiber.Ctx) error {
		id, _ := strconv.Atoi(c.Params("id"))

		return c.JSON(fiber.Map{
			"id": id,
		})
	})

	app.Post("/json", func(c fiber.Ctx) error {
		var in createJSONInput

		if err := c.Bind().Body(&in); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": err.Error(),
			})
		}

		sum := 0
		for _, v := range in.Values {
			sum += v
		}

		return c.JSON(fiber.Map{
			"name":  in.Name,
			"count": len(in.Values),
			"sum":   sum,
		})
	})

	app.Get("/headers", func(c fiber.Ctx) error {
		id := c.Get("X-Bench-Id")
		name := c.Get("X-Bench-Name")

		// Set response header before sending the response.
		c.Set("X-Echo-Id", id)

		return c.JSON(fiber.Map{
			"id":   id,
			"name": name,
		})
	})

	app.Get("/cached-plaintext", func(c fiber.Ctx) error {
		return c.SendString(cachedPlaintext)
	})

	app.Get("/cached-query", func(c fiber.Ctx) error {
		name := c.Query("name")
		age, _ := strconv.Atoi(c.Query("age"))
		key := queryKey{name: name, age: age}
		if body, ok := queryCache.get(key); ok {
			// Hit: replay the cached serialized JSON verbatim.
			c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
			return c.Send(body)
		}
		// Miss: build the response exactly like /query (fiber's JSON render
		// marshals fiber.Map with encoding/json, so the bytes are identical),
		// keep it, then replay it.
		body, _ := json.Marshal(fiber.Map{"name": name, "age": age})
		queryCache.put(key, body)
		c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
		return c.Send(body)
	})

	port := 8080

	if raw := os.Getenv("PORT"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 || parsed > 65535 {
			log.Fatalf("invalid PORT %q", raw)
		}
		port = parsed
	}

	if err := app.Listen(":" + strconv.Itoa(port)); err != nil {
		log.Fatalf("Fiber server: %v", err)
	}
}
