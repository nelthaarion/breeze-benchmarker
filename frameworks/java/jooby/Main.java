import static io.jooby.ExecutionMode.EVENT_LOOP;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import io.jooby.Jooby;
import io.jooby.MediaType;
import io.jooby.ServerOptions;
import io.jooby.StatusCode;
import io.jooby.netty.NettyServer;
import java.util.ArrayList;
import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;

public class Main extends Jooby {

    static final ObjectMapper MAPPER = new ObjectMapper();

    static int port() {
        String p = System.getenv("PORT");
        return p == null || p.isEmpty() ? 8080 : Integer.parseInt(p);
    }

    static long num(String s) {
        try { return Long.parseLong(s); } catch (Exception e) { return 0; }
    }

    static byte[] message() throws Exception {
        return MAPPER.writeValueAsBytes(Map.of("message", "Hello, World!"));
    }

    static byte[] query(String name, String age) throws Exception {
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("name", name == null ? "" : name);
        m.put("age", num(age));
        return MAPPER.writeValueAsBytes(m);
    }

    static byte[] route(String id) throws Exception {
        return MAPPER.writeValueAsBytes(Map.of("id", num(id)));
    }

    static byte[] post(byte[] body) throws Exception {
        JsonNode n = MAPPER.readTree(body);
        long sum = 0;
        int count = 0;
        for (JsonNode v : n.get("values")) { sum += v.asLong(); count++; }
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("name", n.get("name").asText());
        m.put("count", count);
        m.put("sum", sum);
        return MAPPER.writeValueAsBytes(m);
    }

    static byte[] headers(String id, String name) throws Exception {
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("id", id == null ? "" : id);
        m.put("name", name == null ? "" : name);
        return MAPPER.writeValueAsBytes(m);
    }

    // --- cached routes ---

    // The complete plaintext payload, prepared before the server starts (a
    // constant in the binary); the /cached-plaintext handler only replays it.
    static final String CACHED_PLAINTEXT = "Hello, World!";

    // The key covers every input the /cached-query response depends on: the exact
    // name and the parsed age, the same two parameters query() reads.
    record QueryKey(String name, long age) {}

    // A bounded, thread-safe cache of complete serialized JSON responses (Jooby
    // runs handlers on Netty's event loops, one per CPU). One arbitrary entry is
    // evicted when the capacity is reached, which bounds memory; the benchmark's
    // ~256-key working set never reaches it.
    static final int QUERY_CACHE_CAP = 8192;
    static final ConcurrentHashMap<QueryKey, byte[]> QUERY_CACHE = new ConcurrentHashMap<>();

    // The /cached-query response: the cached serialized JSON for (name, age),
    // built on a miss exactly like query() builds it.
    static byte[] cachedQuery(String name, String age) throws Exception {
        QueryKey key = new QueryKey(name == null ? "" : name, num(age));
        byte[] hit = QUERY_CACHE.get(key);
        if (hit != null) {
            return hit;
        }
        byte[] body = query(name, age);
        if (QUERY_CACHE.size() >= QUERY_CACHE_CAP) {
            // bound the cache: drop one arbitrary entry
            Iterator<QueryKey> it = QUERY_CACHE.keySet().iterator();
            if (it.hasNext()) {
                QUERY_CACHE.remove(it.next());
            }
        }
        QUERY_CACHE.put(key, body);
        return body;
    }


    {
        get("/plaintext", ctx -> ctx.setResponseType(MediaType.text).send("Hello, World!"));
        get("/json", ctx -> ctx.setResponseType(MediaType.json).send(message()));
        get("/query", ctx -> ctx.setResponseType(MediaType.json).send(query(ctx.query("name").value(""), ctx.query("age").value(""))));
        get("/route/{id}", ctx -> ctx.setResponseType(MediaType.json).send(route(ctx.path("id").value())));
        post("/json", ctx -> {
            try {
                return ctx.setResponseType(MediaType.json).send(post(ctx.body().bytes()));
            } catch (Exception e) {
                return ctx.send(StatusCode.BAD_REQUEST);
            }
        });
        get("/headers", ctx -> {
            String id = ctx.header("X-Bench-Id").value("");
            ctx.setResponseHeader("X-Echo-Id", id);
            return ctx.setResponseType(MediaType.json).send(headers(id, ctx.header("X-Bench-Name").value("")));
        });
        get("/cached-plaintext", ctx -> ctx.setResponseType(MediaType.text).send(CACHED_PLAINTEXT));
        get("/cached-query", ctx -> ctx.setResponseType(MediaType.json).send(
            cachedQuery(ctx.query("name").value(""), ctx.query("age").value(""))));
    }

    public static void main(String[] args) {
        var options = new ServerOptions().setPort(port()).setDefaultHeaders(false);
        runApp(args, new NettyServer(options), EVENT_LOOP, Main::new);
    }
}
