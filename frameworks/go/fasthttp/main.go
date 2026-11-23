package main

import (
	"encoding/json"
	"os"
	"strconv"

	"github.com/fasthttp/router"
	"github.com/valyala/fasthttp"
)

type item struct {
	ID    int      `json:"id"`
	Name  string   `json:"name"`
	Value int      `json:"value"`
	Tags  []string `json:"tags"`
}

var tags = []string{"a", "b", "c"}

func writeJSON(ctx *fasthttp.RequestCtx, v any) {
	ctx.SetContentType("application/json")
	b, _ := json.Marshal(v)
	ctx.SetBody(b)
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
	r.GET("/large-json", func(ctx *fasthttp.RequestCtx) {
		n, _ := strconv.Atoi(string(ctx.QueryArgs().Peek("n")))
		seed, _ := strconv.Atoi(string(ctx.QueryArgs().Peek("seed")))
		if n < 0 || n > 1_000_000 {
			n = 0
		}
		items := make([]item, n)
		for i := range items {
			items[i] = item{ID: i, Name: "item-" + strconv.Itoa(i), Value: seed + 2*i, Tags: tags}
		}
		writeJSON(ctx, items)
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	_ = fasthttp.ListenAndServe(":"+port, r.Handler)
}
