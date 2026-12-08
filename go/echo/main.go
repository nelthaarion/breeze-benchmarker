package main

import (
	"io"
	"net/http"

	"github.com/labstack/echo/v4"
)

var cachedPlaintext = []byte("Hello, World!")
var cachedQueries = map[string][]byte{"abcdefgh": []byte("abcdefgh"), "ijklmnop": []byte("ijklmnop"), "qrstuvwx": []byte("qrstuvwx")}

func main() {
	e := echo.New()
	e.GET("/", func(c echo.Context) error { return c.String(200, "") })
	e.GET("/user/:id", func(c echo.Context) error { return c.String(200, c.Param("id")) })
	e.POST("/user", func(c echo.Context) error { return c.String(200, "") })
	e.GET("/bench/plaintext", func(c echo.Context) error { return c.String(200, "Hello, World!") })
	e.POST("/bench/json", func(c echo.Context) error { c.Response().Header().Set(echo.HeaderContentType, echo.MIMEApplicationJSON); _, err := io.Copy(c.Response(), c.Request().Body); return err })
	e.GET("/bench/query", func(c echo.Context) error { return c.String(200, c.QueryParam("seed")) })
	e.GET("/bench/path/:id", func(c echo.Context) error { return c.String(200, c.Param("id")) })
	e.GET("/bench/cached/plaintext", func(c echo.Context) error { return c.Blob(200, "text/plain; charset=utf-8", cachedPlaintext) })
	e.GET("/bench/cached/query", func(c echo.Context) error { value, ok := cachedQueries[c.QueryParam("key")]; if !ok { return echo.NewHTTPError(http.StatusNotFound) }; return c.Blob(200, "text/plain; charset=utf-8", value) })
	e.Start(":3000")
}
