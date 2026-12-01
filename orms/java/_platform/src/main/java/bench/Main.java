package bench;

import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;

import java.io.IOException;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * Platform-owned HTTP layer shared by every Java ORM: routing, parameter parsing and JSON are the
 * harness' business (built on the JDK's HttpServer); the ORM's Store supplies the data access.
 * The ORM class is looked up as "Store" with the static factory create(bench.Config).
 */
public final class Main {
    private static final AtomicBoolean DIRECT_BUSY = new AtomicBoolean();

    public static void main(String[] args) throws Exception {
        String url = System.getenv().getOrDefault("DATABASE_URL", "");
        int pool = intEnv("DB_POOL_SIZE", 10);
        Store store = buildStore(url, pool);

        HttpServer server = HttpServer.create(new InetSocketAddress("0.0.0.0", intEnv("PORT", 8080)), 256);
        server.setExecutor(Executors.newFixedThreadPool(16));
        server.createContext("/", exchange -> {
            try {
                handle(exchange, store);
            } catch (Exception e) {
                send(exchange, 500, Map.of("error", String.valueOf(e)));
            } finally {
                exchange.close();
            }
        });
        server.start();
    }

    static Store buildStore(String url, int pool) throws Exception {
        Class<?> cls = Class.forName("Store");
        Object store = cls.getMethod("create", Store.Config.class).invoke(null, new Store.Config(url, pool));
        return (Store) store;
    }

    private static int intEnv(String name, int def) {
        String v = System.getenv(name);
        if (v == null || v.isEmpty()) {
            return def;
        }
        try {
            return Integer.parseInt(v);
        } catch (NumberFormatException e) {
            return def;
        }
    }

    private static void handle(HttpExchange ex, Store st) throws Exception {
        String path = ex.getRequestURI().getPath();
        String method = ex.getRequestMethod();
        Map<String, String> q = queryParams(ex);
        if ("POST".equals(method) && "/_bench/run".equals(path)) {
            handleDirect(ex, st);
        } else if ("GET".equals(method) && "/orm/single".equals(path)) {
            Store.User u = st.single(intParam(q, "id", 0));
            send(ex, u != null ? 200 : 404, u != null ? user(u) : Map.of("error", "not found"));
        } else if ("GET".equals(method) && "/orm/multiple".equals(path)) {
            int limit = clampInt(intParam(q, "limit", 20), 1, 100, 20);
            List<Object> items = new ArrayList<>();
            for (Store.User u : st.multiple(limit, Math.max(intParam(q, "offset", 0), 0))) {
                items.add(user(u));
            }
            send(ex, 200, Map.of("items", items));
        } else if ("GET".equals(method) && "/orm/complex".equals(path)) {
            String country = q.getOrDefault("country", "");
            List<Object> items = new ArrayList<>();
            for (Store.ComplexRow r : st.complex(country, intParam(q, "min_views", 900))) {
                Map<String, Object> m = new LinkedHashMap<>();
                m.put("post_id", r.postId);
                m.put("title", r.title);
                m.put("views", r.views);
                m.put("author", r.author);
                m.put("comment_count", r.commentCount);
                items.add(m);
            }
            send(ex, 200, Map.of("items", items));
        } else if ("POST".equals(method) && "/orm/insert".equals(path)) {
            Map<String, Object> body = body(ex);
            send(ex, 201, Map.of("id", st.insert(newUser(body))));
        } else if ("POST".equals(method) && "/orm/bulk-insert".equals(path)) {
            List<Object> raw = (List<Object>) body(ex).getOrDefault("users", List.of());
            List<Store.NewUser> users = new ArrayList<>();
            for (Object o : raw) {
                users.add(newUser((Map<String, Object>) o));
            }
            send(ex, 201, Map.of("inserted", st.bulkInsert(users)));
        } else if ("PUT".equals(method) && "/orm/update".equals(path)) {
            send(ex, 200, Map.of("updated", st.update(intBody(body(ex), "user_id", 0))));
        } else if ("DELETE".equals(method) && "/orm/delete".equals(path)) {
            send(ex, 200, Map.of("deleted", st.delete(intParam(q, "id", 0))));
        } else if ("GET".equals(method) && "/orm/relations".equals(path)) {
            Store.UserWithPosts u = st.relations(intParam(q, "user_id", 0));
            if (u == null) {
                send(ex, 404, Map.of("error", "not found"));
            } else {
                Map<String, Object> m = user(u.user);
                List<Object> posts = new ArrayList<>();
                for (Store.Post p : u.posts) {
                    Map<String, Object> pm = new LinkedHashMap<>();
                    pm.put("id", p.id);
                    pm.put("title", p.title);
                    List<Object> comments = new ArrayList<>();
                    for (Store.Comment c : p.comments) {
                        Map<String, Object> cm = new LinkedHashMap<>();
                        cm.put("id", c.id);
                        cm.put("body", c.body);
                        comments.add(cm);
                    }
                    pm.put("comments", comments);
                    posts.add(pm);
                }
                m.put("posts", posts);
                send(ex, 200, m);
            }
        } else {
            sendRaw(ex, 404, "not found");
        }
    }

    private static void handleDirect(HttpExchange ex, Store st) throws IOException {
        if (!DIRECT_BUSY.compareAndSet(false, true)) {
            send(ex, 409, Map.of("error", "direct run already active"));
            return;
        }
        try {
            Direct.Command c = command(body(ex));
            // The JDK HttpServer cannot observe the control connection going away (the Go harness
            // uses the request context, Node the response 'close' event); an aborted run keeps the
            // busy flag until its own duration ends, which the engine's duration+30 s timeout bounds.
            Direct.Cancelled cancelled = () -> false;
            Map<String, Object> summary = Direct.run(st, c, cancelled);
            send(ex, 200, summary);
        } catch (Exception e) { // invalid command or unknown endpoint
            send(ex, 400, Map.of("error", String.valueOf(e.getMessage() != null ? e.getMessage() : e)));
        } finally {
            DIRECT_BUSY.set(false);
        }
    }

    private static Direct.Command command(Map<String, Object> body) {
        Direct.Command c = new Direct.Command();
        c.endpoint = str(body.get("endpoint"));
        c.durationMs = integral(body.get("duration_ms"), "duration_ms");
        c.concurrency = integral(body.get("concurrency"), "concurrency");
        c.rate = integral(body.get("rate"), "rate");
        c.rateEnd = integral(body.getOrDefault("rate_end", 0L), "rate_end");
        c.seed = integral(body.get("seed"), "seed");
        c.scratchRows = integral(body.get("scratch_rows"), "scratch_rows");
        c.nonce = str(body.get("nonce"));
        return c;
    }

    private static long integral(Object o, String name) {
        if (o == null) {
            return 0;
        }
        if (!(o instanceof Number) || ((Number) o).doubleValue() != ((Number) o).longValue()) {
            throw new Direct.InvalidCommandException("invalid " + name);
        }
        return ((Number) o).longValue();
    }

    private static String str(Object o) { return o instanceof String ? (String) o : null; }

    private static Map<String, Object> user(Store.User u) {
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("id", u.id);
        m.put("name", u.name);
        m.put("email", u.email);
        m.put("country", u.country);
        m.put("age", u.age);
        return m;
    }

    private static Store.NewUser newUser(Map<String, Object> body) {
        return new Store.NewUser(str(body.get("name")), str(body.get("email")),
                str(body.get("country")), intBody(body, "age", 0));
    }

    private static Map<String, Object> body(HttpExchange ex) throws IOException {
        byte[] data = ex.getRequestBody().readAllBytes();
        if (data.length == 0) {
            return Map.of();
        }
        Object parsed = Json.parse(new String(data, StandardCharsets.UTF_8));
        return parsed instanceof Map ? (Map<String, Object>) parsed : Map.of();
    }

    private static Map<String, String> queryParams(HttpExchange ex) {
        Map<String, String> out = new LinkedHashMap<>();
        String query = ex.getRequestURI().getRawQuery();
        if (query == null || query.isEmpty()) {
            return out;
        }
        for (String pair : query.split("&")) {
            int eq = pair.indexOf('=');
            String key = eq < 0 ? pair : pair.substring(0, eq);
            String value = eq < 0 ? "" : pair.substring(eq + 1);
            out.put(urlDecode(key), urlDecode(value));
        }
        return out;
    }

    private static String urlDecode(String s) {
        return java.net.URLDecoder.decode(s, StandardCharsets.UTF_8);
    }

    private static int intParam(Map<String, String> q, String key, int def) {
        String v = q.get(key);
        if (v == null || v.isEmpty()) {
            return def;
        }
        try {
            return Integer.parseInt(v);
        } catch (NumberFormatException e) {
            return def;
        }
    }

    private static int intBody(Map<String, Object> q, String key, int def) {
        Object v = q.get(key);
        if (v instanceof Number) {
            return ((Number) v).intValue();
        }
        if (v instanceof String && !((String) v).isEmpty()) {
            try {
                return Integer.parseInt((String) v);
            } catch (NumberFormatException e) {
                return def;
            }
        }
        return def;
    }

    private static int clampInt(int v, int lo, int hi, int def) {
        return v < lo || v > hi ? def : v;
    }

    private static void send(HttpExchange ex, int status, Object body) throws IOException {
        sendRaw(ex, status, Json.write(body));
    }

    private static void sendRaw(HttpExchange ex, int status, String body) throws IOException {
        byte[] data = body.getBytes(StandardCharsets.UTF_8);
        ex.getResponseHeaders().set("Content-Type", "application/json");
        ex.sendResponseHeaders(status, data.length == 0 ? -1 : data.length);
        try (OutputStream out = ex.getResponseBody()) {
            out.write(data);
        }
    }
}
