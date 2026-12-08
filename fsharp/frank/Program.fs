open Frank.Builder
open Microsoft.AspNetCore.Hosting
open Microsoft.AspNetCore.Http
open Microsoft.AspNetCore.Routing
open Microsoft.Extensions.Logging
open System
open System.IO
open System.Text
open System.Threading.Tasks

let textResponse (body: string) (ctx: HttpContext) =
    ctx.Response.ContentType <- "text/plain"
    ctx.Response.WriteAsync(body)

let home =
    resource "/" {
        name "Hello Name"
        get (fun _ -> Task.CompletedTask)
    }

let userId =
    resource "/user/{id}" {
        name "User Id"
        get (fun (ctx: HttpContext) ->
            let userId = ctx.GetRouteValue("id")
            ctx.Response.WriteAsync(string userId))
    }

let user =
    resource "/user" {
        name "User"
        post (fun _ -> Task.CompletedTask)
    }

let cachedQueries =
    dict [ "abcdefgh", "abcdefgh"; "ijklmnop", "ijklmnop"; "qrstuvwx", "qrstuvwx" ]

let benchPlaintext =
    resource "/bench/plaintext" {
        name "Benchmark Plaintext"
        get (fun ctx -> textResponse "Hello, World!" ctx)
    }

let benchJson =
    resource "/bench/json" {
        name "Benchmark JSON Echo"
        post (fun (ctx: HttpContext) -> task {
            ctx.Response.ContentType <- "application/json"
            use reader = new StreamReader(ctx.Request.Body, Encoding.UTF8, false, 1024, true)
            let! body = reader.ReadToEndAsync()
            let body = if String.IsNullOrEmpty body then "{}" else body
            do! ctx.Response.WriteAsync(body)
        })
    }

let benchQuery =
    resource "/bench/query" {
        name "Benchmark Query"
        get (fun ctx -> textResponse (ctx.Request.Query["seed"].ToString()) ctx)
    }

let benchPath =
    resource "/bench/path/{id}" {
        name "Benchmark Path"
        get (fun ctx -> textResponse (string (ctx.GetRouteValue("id"))) ctx)
    }

let benchCachedPlaintext =
    resource "/bench/cached/plaintext" {
        name "Benchmark Cached Plaintext"
        get (fun ctx -> textResponse "Hello, World!" ctx)
    }

let benchCachedQuery =
    resource "/bench/cached/query" {
        name "Benchmark Cached Query"
        get (fun ctx ->
            match cachedQueries.TryGetValue(ctx.Request.Query["key"].ToString()) with
            | true, value -> textResponse value ctx
            | _ ->
                ctx.Response.StatusCode <- 404
                Task.CompletedTask)
    }

let args = System.Environment.GetCommandLineArgs()

webHost args {
    configure (fun bldr -> bldr.UseKestrel(fun c -> c.AddServerHeader <- false).ConfigureLogging(fun c -> c.ClearProviders() |> ignore))
    resource home
    resource userId
    resource user
    resource benchPlaintext
    resource benchJson
    resource benchQuery
    resource benchPath
    resource benchCachedPlaintext
    resource benchCachedQuery
}
