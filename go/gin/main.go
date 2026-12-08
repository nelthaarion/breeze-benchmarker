package main

import (
	"github.com/gin-gonic/gin"
)

var cachedPlaintext = []byte("Hello, World!")
var cachedQueries = map[string][]byte{"abcdefgh": []byte("abcdefgh"), "ijklmnop": []byte("ijklmnop"), "qrstuvwx": []byte("qrstuvwx")}

func main() {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.GET("/", func(c *gin.Context) { c.Writer.Write([]byte("")) })
	r.GET("/user/:name", func(c *gin.Context) { c.Writer.Write([]byte(c.Param("name"))) })
	r.POST("/user", func(c *gin.Context) { c.Writer.Write([]byte("")) })
	r.GET("/bench/plaintext", func(c *gin.Context) { c.Writer.Write([]byte("Hello, World!")) })
	r.POST("/bench/json", func(c *gin.Context) { c.Header("Content-Type", "application/json"); c.Data(200, "application/json", c.Request.BodyBytes()) })
	r.GET("/bench/query", func(c *gin.Context) { c.Writer.Write([]byte(c.Query("seed"))) })
	r.GET("/bench/path/:id", func(c *gin.Context) { c.Writer.Write([]byte(c.Param("id"))) })
	r.GET("/bench/cached/plaintext", func(c *gin.Context) { c.Writer.Write(cachedPlaintext) })
	r.GET("/bench/cached/query", func(c *gin.Context) { value, ok := cachedQueries[c.Query("key")]; if !ok { c.Status(404); return }; c.Writer.Write(value) })
	r.Run(":3000")
}
