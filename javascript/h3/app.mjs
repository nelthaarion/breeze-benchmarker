import { createServer } from "node:http";
import { createApp, eventHandler, toNodeListener, createRouter, getQuery, readBody } from "h3";

const cached = new Map([["abcdefgh","abcdefgh"],["ijklmnop","ijklmnop"],["qrstuvwx","qrstuvwx"]]);
const router = createRouter()
  .get("/", eventHandler(() => ""))
  .get("/user/:id", eventHandler((event) => event.context.params.id))
  .post("/user", eventHandler(() => ""))
  .get("/bench/plaintext", eventHandler((event) => { event.node.res.setHeader("content-type","text/plain"); return "Hello, World!"; }))
  .post("/bench/json", eventHandler(async (event) => { event.node.res.setHeader("content-type","application/json"); return JSON.stringify(await readBody(event) ?? {}); }))
  .get("/bench/query", eventHandler((event) => { event.node.res.setHeader("content-type","text/plain"); return String(getQuery(event).seed ?? ""); }))
  .get("/bench/path/:id", eventHandler((event) => { event.node.res.setHeader("content-type","text/plain"); return event.context.params.id; }))
  .get("/bench/cached/plaintext", eventHandler((event) => { event.node.res.setHeader("content-type","text/plain"); return "Hello, World!"; }))
  .get("/bench/cached/query", eventHandler((event) => { event.node.res.setHeader("content-type","text/plain"); const value = cached.get(String(getQuery(event).key ?? "")); if (value === undefined) { event.node.res.statusCode = 404; return ""; } return value; }));
createServer(toNodeListener(createApp().use(router))).listen(3000, "0.0.0.0");
