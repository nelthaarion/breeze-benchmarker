module Program

open Falco
open Falco.Routing
open Microsoft.AspNetCore.Builder
open Microsoft.AspNetCore.Http
open Microsoft.Extensions.Logging
open System.Text

let text body = Response.withContentType "text/plain" >> Response.ofString Encoding.UTF8 body

let jsonEcho : HttpHandler = fun ctx ->
    task {
        let! body = Request.getBodyString ctx
        ctx.Response.ContentType <- "application/json"
        return! Response.ofString Encoding.UTF8 body ctx
    }

let cachedQueries =
    dict [ "abcdefgh", "abcdefgh"; "ijklmnop", "ijklmnop"; "qrstuvwx", "qrstuvwx" ]

let cachedQuery : HttpHandler = fun ctx ->
    let key = ctx.Request.Query["key"].ToString()
    match cachedQueries.TryGetValue key with
    | true, value -> text value ctx
    | _ -> (Response.withStatusCode 404 >> text "") ctx

[<EntryPoint>]
let main args =
    let bldr = WebApplication.CreateBuilder(args)
    bldr.Logging.ClearProviders() |> ignore
    let wapp = bldr.Build()

    wapp.UseRouting()
        .UseFalco([
            mapGet "/user/{id}" (fun r -> r.GetString "id") Response.ofPlainText
            post "/user" Response.ofEmpty
            get "/" Response.ofEmpty

            get "/bench/plaintext" (text "Hello, World!")
            post "/bench/json" jsonEcho
            get "/bench/query" (fun ctx -> text (ctx.Request.Query["seed"].ToString()) ctx)
            get "/bench/path/{id}" (fun ctx -> text (string ctx.Request.RouteValues["id"]) ctx)
            get "/bench/cached/plaintext" (text "Hello, World!")
            get "/bench/cached/query" cachedQuery
        ])
        .Run()
    0
