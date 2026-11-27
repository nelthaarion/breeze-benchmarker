package main

import (
	"log"
	"os"
	"strconv"

	"github.com/gofiber/fiber/v3"
)

type createJSONInput struct {
	Name   string `json:"name"`
	Values []int  `json:"values"`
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
