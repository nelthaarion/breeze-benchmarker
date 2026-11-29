package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"sync"

	"github.com/gin-gonic/gin"
)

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
// responses (gin handlers run on many goroutines at once). One arbitrary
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
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()

	r.GET("/plaintext", func(c *gin.Context) {
		c.String(http.StatusOK, "Hello, World!")
	})

	r.GET("/json", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"message": "Hello, World!"})
	})

	r.GET("/query", func(c *gin.Context) {
		age, _ := strconv.Atoi(c.Query("age"))
		c.JSON(http.StatusOK, gin.H{"name": c.Query("name"), "age": age})
	})

	r.GET("/route/:id", func(c *gin.Context) {
		id, _ := strconv.Atoi(c.Param("id"))
		c.JSON(http.StatusOK, gin.H{"id": id})
	})

	r.POST("/json", func(c *gin.Context) {
		var in struct {
			Name   string `json:"name"`
			Values []int  `json:"values"`
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		sum := 0
		for _, v := range in.Values {
			sum += v
		}
		c.JSON(http.StatusOK, gin.H{"name": in.Name, "count": len(in.Values), "sum": sum})
	})

	r.GET("/headers", func(c *gin.Context) {
		id := c.GetHeader("X-Bench-Id")
		c.Header("X-Echo-Id", id)
		c.JSON(http.StatusOK, gin.H{"id": id, "name": c.GetHeader("X-Bench-Name")})
	})

	r.GET("/cached-plaintext", func(c *gin.Context) {
		c.String(http.StatusOK, cachedPlaintext)
	})

	r.GET("/cached-query", func(c *gin.Context) {
		name := c.Query("name")
		age, _ := strconv.Atoi(c.Query("age"))
		key := queryKey{name: name, age: age}
		if body, ok := queryCache.get(key); ok {
			c.Data(http.StatusOK, "application/json", body)
			return
		}
		// Miss: build the response exactly like /query (gin's JSON render
		// marshals gin.H with encoding/json, so the bytes are identical),
		// keep it, then replay it.
		body, _ := json.Marshal(gin.H{"name": name, "age": age})
		queryCache.put(key, body)
		c.Data(http.StatusOK, "application/json", body)
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	_ = r.Run(":" + port)
}
