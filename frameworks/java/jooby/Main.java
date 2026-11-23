import static io.jooby.ExecutionMode.EVENT_LOOP;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import io.jooby.Jooby;
import io.jooby.MediaType;
import io.jooby.ServerOptions;
import io.jooby.StatusCode;
import io.jooby.netty.NettyServer;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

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

    static byte[] large(String nStr, String seedStr) throws Exception {
        long n = num(nStr);
        long seed = num(seedStr);
        if (n < 0 || n > 1_000_000) n = 0;
        List<Map<String, Object>> items = new ArrayList<>((int) n);
        List<String> tags = List.of("a", "b", "c");
        for (int i = 0; i < n; i++) {
            Map<String, Object> m = new LinkedHashMap<>(8);
            m.put("id", i);
            m.put("name", "item-" + i);
            m.put("value", seed + 2L * i);
            m.put("tags", tags);
            items.add(m);
        }
        return MAPPER.writeValueAsBytes(items);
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
        get("/large-json", ctx -> ctx.setResponseType(MediaType.json).send(large(ctx.query("n").value("0"), ctx.query("seed").value("0"))));
    }

    public static void main(String[] args) {
        var options = new ServerOptions().setPort(port()).setDefaultHeaders(false);
        runApp(args, new NettyServer(options), EVENT_LOOP, Main::new);
    }
}
