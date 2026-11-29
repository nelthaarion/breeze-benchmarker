import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import io.activej.config.Config;
import io.activej.http.AsyncServlet;
import io.activej.http.HttpHeaders;
import io.activej.http.HttpResponse;
import io.activej.http.RoutingServlet;
import io.activej.inject.annotation.Provides;
import io.activej.inject.module.AbstractModule;
import io.activej.inject.module.Module;
import io.activej.launchers.http.MultithreadedHttpServerLauncher;
import io.activej.reactor.Reactor;
import io.activej.worker.annotation.Worker;
import java.net.InetSocketAddress;
import java.util.ArrayList;
import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.nio.charset.StandardCharsets;

import static io.activej.config.Config.ofSystemProperties;
import static io.activej.config.converter.ConfigConverters.ofInetSocketAddress;
import static io.activej.http.HttpMethod.GET;
import static io.activej.http.HttpMethod.POST;

public final class Main extends MultithreadedHttpServerLauncher {

    static final ObjectMapper MAPPER = new ObjectMapper();

    static int port() {
        String p = System.getenv("PORT");
        return p == null || p.isEmpty() ? 8080 : Integer.parseInt(p);
    }

    static long num(String s) {
        try { return Long.parseLong(s); } catch (Exception e) { return 0; }
    }

    static byte[] encode(Object value) {
        try {
            return MAPPER.writeValueAsBytes(value);
        } catch (Exception e) {
            throw new IllegalStateException("Could not encode benchmark JSON", e);
        }
    }

    static byte[] message() {
        return encode(Map.of("message", "Hello, World!"));
    }

    static byte[] query(String name, String age) {
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("name", name == null ? "" : name);
        m.put("age", num(age));
        return encode(m);
    }

    static byte[] route(String id) {
        return encode(Map.of("id", num(id)));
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
        return encode(m);
    }

    static byte[] headers(String id, String name) {
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("id", id == null ? "" : id);
        m.put("name", name == null ? "" : name);
        return encode(m);
    }


    static HttpResponse jsonResponse(byte[] body) {
        return HttpResponse.ok200()
            .withJson(new String(body, StandardCharsets.UTF_8))
            .build();
    }

    // --- cached routes ---

    // The complete plaintext payload, prepared before the server starts (a
    // constant in the binary); the /cached-plaintext handler only replays it.
    static final String CACHED_PLAINTEXT = "Hello, World!";

    // The key covers every input the /cached-query response depends on: the exact
    // name and the parsed age, the same two parameters query() reads.
    record QueryKey(String name, long age) {}

    // A bounded, thread-safe cache of complete serialized JSON responses. The
    // servlet instance is created per worker (one event loop per CPU), and a
    // ConcurrentHashMap keeps it correct regardless of how requests are
    // dispatched. One arbitrary entry is evicted when the capacity is reached,
    // which bounds memory; the benchmark's ~256-key working set never reaches it.
    static final int QUERY_CACHE_CAP = 8192;
    static final ConcurrentHashMap<QueryKey, byte[]> QUERY_CACHE = new ConcurrentHashMap<>();

    // The /cached-query response: the cached serialized JSON for (name, age),
    // built on a miss exactly like query() builds it.
    static byte[] cachedQuery(String name, String age) {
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

    @Provides
    @Worker
    AsyncServlet mainServlet(Reactor reactor) {
        return RoutingServlet.builder(reactor)
            .with(GET, "/plaintext", request -> HttpResponse.ok200()
                .withPlainText("Hello, World!")
                .toPromise())
            .with(GET, "/json", request -> jsonResponse(message()).toPromise())
            .with(GET, "/query", request -> jsonResponse(query(
                request.getQueryParameter("name"), request.getQueryParameter("age"))).toPromise())
            .with(GET, "/route/:id", request -> jsonResponse(
                route(request.getPathParameter("id"))).toPromise())
            .with(POST, "/json", request -> request.loadBody().map(body -> {
                try {
                    return jsonResponse(post(body.getArray()));
                } catch (Exception e) {
                    return HttpResponse.ofCode(400).build();
                }
            }))
            .with(GET, "/headers", request -> {
                String id = request.getHeader(HttpHeaders.of("X-Bench-Id"));
                String name = request.getHeader(HttpHeaders.of("X-Bench-Name"));
                return HttpResponse.ok200()
                    .withJson(new String(headers(id, name), StandardCharsets.UTF_8))
                    .withHeader(HttpHeaders.of("X-Echo-Id"), id == null ? "" : id)
                    .toPromise();
            })
            .with(GET, "/cached-plaintext", request -> HttpResponse.ok200()
                .withPlainText(CACHED_PLAINTEXT)
                .toPromise())
            .with(GET, "/cached-query", request -> jsonResponse(cachedQuery(
                request.getQueryParameter("name"), request.getQueryParameter("age"))).toPromise())
            .build();
    }

    @Override
    protected Module getOverrideModule() {
        return new AbstractModule() {
            @Provides
            Config config() {
                return Config.create()
                    .with("http.listenAddresses", Config.ofValue(ofInetSocketAddress(), new InetSocketAddress(port())))
                    .with("workers", "" + Runtime.getRuntime().availableProcessors())
                    .overrideWith(ofSystemProperties("config"));
            }
        };
    }

    public static void main(String[] args) throws Exception {
        new Main().launch(args);
    }
}
