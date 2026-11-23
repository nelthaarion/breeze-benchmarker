package main

import (
	"encoding/json"
	"os"
	"strconv"

	"git.urbach.dev/go/web"
)

type item struct {
	ID    int      `json:"id"`
	Name  string   `json:"name"`
	Value int      `json:"value"`
	Tags  []string `json:"tags"`
}

var tags = []string{"a", "b", "c"}

func writeJSON(ctx web.Context, v any) error {
	ctx.Response().SetHeader("Content-Type", "application/json")
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return ctx.Bytes(b)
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
		age, _ := strconv.Atoi(ctx.Request().Query("age"))
		return writeJSON(ctx, map[string]any{"name": ctx.Request().Query("name"), "age": age})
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
		if err := json.Unmarshal(ctx.Request().Body(), &in); err != nil {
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
	server.Get("/large-json", func(ctx web.Context) error {
		n, _ := strconv.Atoi(ctx.Request().Query("n"))
		seed, _ := strconv.Atoi(ctx.Request().Query("seed"))
		if n < 0 || n > 1_000_000 {
			n = 0
		}
		items := make([]item, n)
		for i := range items {
			items[i] = item{ID: i, Name: "item-" + strconv.Itoa(i), Value: seed + 2*i, Tags: tags}
		}
		return writeJSON(ctx, items)
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	server.Run(":" + port)
}
