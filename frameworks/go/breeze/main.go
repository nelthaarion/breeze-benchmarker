package main

import (
	"log"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/nelthaarion/breeze/v2"
)

type item struct {
	ID    int      `json:"id"`
	Name  string   `json:"name"`
	Value int      `json:"value"`
	Tags  []string `json:"tags"`
}

type createJSONInput struct {
	Name   string `json:"name"`
	Values []int  `json:"values"`
}

var tags = []string{"a", "b", "c"}

func main() {
	router := breeze.NewRouter()

	router.Handle(breeze.GET, "/plaintext", func(ctx *breeze.Context) error {
		return ctx.WriteString("Hello, World!")
	})

	router.Handle(breeze.GET, "/json", func(ctx *breeze.Context) error {
		return ctx.JSON(map[string]any{"message": "Hello, World!"})
	})

	router.Handle(breeze.GET, "/query", func(ctx *breeze.Context) error {
		age, _ := strconv.Atoi(ctx.Query("age"))
		return ctx.JSON(map[string]any{
			"name": ctx.Query("name"),
			"age":  age,
		})
	})

	router.Handle(breeze.GET, "/route/:id", func(ctx *breeze.Context) error {
		id, _ := strconv.Atoi(ctx.Param("id"))
		return ctx.JSON(map[string]any{"id": id})
	})

	router.Handle(breeze.POST, "/json", func(ctx *breeze.Context) error {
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

	router.Handle(breeze.GET, "/headers", func(ctx *breeze.Context) error {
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

	router.Handle(breeze.GET, "/large-json", func(ctx *breeze.Context) error {
		n, _ := strconv.Atoi(ctx.Query("n"))
		seed, _ := strconv.Atoi(ctx.Query("seed"))
		if n < 0 || n > 1_000_000 {
			n = 0
		}

		items := make([]item, n)
		for i := range items {
			items[i] = item{
				ID:    i,
				Name:  "item-" + strconv.Itoa(i),
				Value: seed + 2*i,
				Tags:  tags,
			}
		}
		return ctx.JSON(items)
	})

	pool := breeze.NewEventLoopWorkerPool(runtime.NumCPU())
	app := breeze.New(router, pool)

	// Requested performance settings. Configure both before Run.
	app.SetZeroCopyHeaders(true)
	app.SetPollYield(breeze.PollYieldNever)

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
