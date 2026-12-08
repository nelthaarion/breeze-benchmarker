import { createServer } from "node:http";
import { H3, toNodeHandler } from "h3";

const cached = new Map([
  ["abcdefgh", "abcdefgh"],
  ["ijklmnop", "ijklmnop"],
  ["qrstuvwx", "qrstuvwx"],
]);

const app = new H3();

app.get("/", () => "");
app.get("/user/:id", (event) => event.context.params.id);
app.post("/user", () => "");

app.get("/bench/plaintext", (event) => {
  event.res.headers.set("content-type", "text/plain");
  return "Hello, World!";
});

app.post("/bench/json", async (event) => {
  return await event.req.json();
});

app.get("/bench/query", (event) => {
  event.res.headers.set("content-type", "text/plain");
  return event.url.searchParams.get("seed") ?? "";
});

app.get("/bench/path/:id", (event) => {
  event.res.headers.set("content-type", "text/plain");
  return event.context.params.id;
});

app.get("/bench/cached/plaintext", (event) => {
  event.res.headers.set("content-type", "text/plain");
  return "Hello, World!";
});

app.get("/bench/cached/query", (event) => {
  event.res.headers.set("content-type", "text/plain");
  const value = cached.get(event.url.searchParams.get("key") ?? "");
  if (value === undefined) {
    event.res.status = 404;
    return "";
  }
  return value;
});

createServer(toNodeHandler(app)).listen(3000, "0.0.0.0");
