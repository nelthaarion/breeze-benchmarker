import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import io.activej.config.Config;
import io.activej.http.AsyncServlet;
import io.activej.http.ContentTypes;
import io.activej.http.HttpHeaderValue;
import io.activej.http.HttpHeaders;
import io.activej.http.HttpResponse;
import io.activej.http.RoutingServlet;
import io.activej.inject.annotation.Provides;
import io.activej.inject.module.AbstractModule;
import io.activej.inject.module.Module;
import io.activej.launchers.http.MultithreadedHttpServerLauncher;
import io.activej.worker.annotation.Worker;
import java.net.InetSocketAddress;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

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

    static HttpResponse json(byte[] body) {
        return HttpResponse.ok200().withHeader(HttpHeaders.CONTENT_TYPE, HttpHeaderValue.ofContentType(ContentTypes.JSON_UTF_8)).withBody(body);
    }

    @Provides
    @Worker
    AsyncServlet mainServlet() {
        return RoutingServlet.builder()
            .with(GET, "/plaintext", request -> HttpResponse.ok200()
                .withHeader(HttpHeaders.CONTENT_TYPE, HttpHeaderValue.ofContentType(ContentTypes.PLAIN_TEXT_UTF_8))
                .withBody("Hello, World!".getBytes()))
            .with(GET, "/json", request -> json(message()))
            .with(GET, "/query", request -> json(query(request.getQueryParameter("name"), request.getQueryParameter("age"))))
            .with(GET, "/route/:id", request -> json(route(request.getPathParameter("id"))))
            .with(POST, "/json", request -> request.loadBody().map(body -> {
                try {
                    return json(post(body.getArray()));
                } catch (Exception e) {
                    return HttpResponse.ofCode(400);
                }
            }))
            .with(GET, "/headers", request -> {
                String id = request.getHeader(HttpHeaders.of("X-Bench-Id"));
                String name = request.getHeader(HttpHeaders.of("X-Bench-Name"));
                return json(headers(id, name)).withHeader(HttpHeaders.of("X-Echo-Id"), id == null ? "" : id);
            })
            .with(GET, "/large-json", request -> json(large(request.getQueryParameter("n"), request.getQueryParameter("seed"))))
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
