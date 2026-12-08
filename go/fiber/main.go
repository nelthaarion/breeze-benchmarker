package main

import (
	"log"

	"github.com/gofiber/fiber/v3"
)

var cachedPlaintext = []byte("Hello, World!")
var cachedQueries = map[string][]byte{"abcdefgh": []byte("abcdefgh"), "ijklmnop": []byte("ijklmnop"), "qrstuvwx": []byte("qrstuvwx")}

func main() {
	app := fiber.New(fiber.Config{CaseSensitive: true, StrictRouting: true, DisableHeaderNormalizing: true})
	app.Get("/", func(c fiber.Ctx) error { return nil })
	app.Get("/user/:id", func(c fiber.Ctx) error { return c.SendString(c.Params("id")) })
	app.Post("/user", func(c fiber.Ctx) error { return nil })
	app.Get("/bench/plaintext", func(c fiber.Ctx) error { return c.SendString("Hello, World!") })
	app.Post("/bench/json", func(c fiber.Ctx) error { c.Set("Content-Type", "application/json"); return c.Send(c.Body()) })
	app.Get("/bench/query", func(c fiber.Ctx) error { return c.SendString(c.Query("seed")) })
	app.Get("/bench/path/:id", func(c fiber.Ctx) error { return c.SendString(c.Params("id")) })
	app.Get("/bench/cached/plaintext", func(c fiber.Ctx) error { return c.Send(cachedPlaintext) })
	app.Get("/bench/cached/query", func(c fiber.Ctx) error { value, ok := cachedQueries[c.Query("key")]; if !ok { return c.SendStatus(404) }; return c.Send(value) })
	log.Fatal(app.Listen(":3000", fiber.ListenConfig{EnablePrefork: false, DisableStartupMessage: true}))
}
