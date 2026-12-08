package controllers

import (
 "io"
 "net/http"
 httpcontract "github.com/goravel/framework/contracts/http"
)

type ApiController struct{}
func NewApiController()*ApiController{return &ApiController{}}
var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func (r *ApiController) Index(ctx httpcontract.Context) httpcontract.Response{return ctx.Response().Success().String("")}
func (r *ApiController) ShowUser(ctx http.Context) http.Response{return ctx.Response().Success().String(ctx.Request().Route("id"))}
func (r *ApiController) CreateUser(ctx http.Context) http.Response{return ctx.Response().Success().String("")}
func (r *ApiController) Plaintext(ctx http.Context) http.Response{return ctx.Response().Success().Data(http.StatusOK,"text/plain; charset=utf-8",cachedPlaintext)}
func (r *ApiController) JSON(ctx http.Context) http.Response{
 body,err:=io.ReadAll(ctx.Request().Origin().Body)
 if err!=nil{return ctx.Response().Status(http.StatusBadRequest).String("invalid body")}
 return ctx.Response().Success().Data(http.StatusOK,"application/json",body)
}
func (r *ApiController) Query(ctx http.Context) http.Response{return ctx.Response().Success().String(ctx.Request().Query("seed"))}
func (r *ApiController) PathParam(ctx http.Context) http.Response{return ctx.Response().Success().String(ctx.Request().Route("id"))}
func (r *ApiController) CachedPlaintext(ctx http.Context) http.Response{return ctx.Response().Success().Data(http.StatusOK,"text/plain; charset=utf-8",cachedPlaintext)}
func (r *ApiController) CachedQuery(ctx http.Context) http.Response{
 value,ok:=cachedQueries[ctx.Request().Query("key")]
 if !ok{return ctx.Response().Status(http.StatusNotFound).String("")}
 return ctx.Response().Success().Data(http.StatusOK,"text/plain; charset=utf-8",value)
}
