package main

import (
	"net/http"
	"os"
	"strconv"

	"github.com/gin-gonic/gin"
)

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


	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	_ = r.Run(":" + port)
}
