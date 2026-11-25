package main

import (
	"encoding/json"
	"io"
	"net/url"
	"os"
	"strconv"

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

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	server.Run(":" + port)
}
