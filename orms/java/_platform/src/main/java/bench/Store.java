package bench;

import java.io.InputStream;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.regex.Pattern;

/**
 * The store contract shared by every Java ORM. One method call per HTTP request; the platform's
 * HTTP layer (bench.Main) parses the request, calls exactly one method and writes the contract's
 * JSON. An ORM contributes Store.java with
 *
 *     public class Store implements bench.Store {
 *         public static Store create(bench.Config cfg) throws Exception { ... }
 *     }
 *
 * and only ever sees bench.Config (database URL + the platform pool size); never the environment.
 */
public interface Store {
    User single(int id) throws Exception;                       // null = not found
    List<User> multiple(int limit, int offset) throws Exception;
    List<ComplexRow> complex(String country, int minViews) throws Exception;
    int insert(NewUser u) throws Exception;
    int bulkInsert(List<NewUser> users) throws Exception;
    long update(int userId) throws Exception;
    long delete(int id) throws Exception;
    UserWithPosts relations(int userId) throws Exception;      // null = not found

    final class User {
        public int id, age;
        public String name, email, country;

        public User(int id, String name, String email, String country, int age) {
            this.id = id; this.name = name; this.email = email; this.country = country; this.age = age;
        }
    }

    final class NewUser {
        public final String name, email, country;
        public final int age;

        public NewUser(String name, String email, String country, int age) {
            this.name = name; this.email = email; this.country = country; this.age = age;
        }
    }

    final class ComplexRow {
        public int postId, views, commentCount;
        public String title, author;

        public ComplexRow(int postId, String title, int views, String author, int commentCount) {
            this.postId = postId; this.title = title; this.views = views;
            this.author = author; this.commentCount = commentCount;
        }
    }

    final class Comment {
        public int id;
        public String body;

        public Comment(int id, String body) { this.id = id; this.body = body; }
    }

    final class Post {
        public int id;
        public String title;
        public List<Comment> comments = new ArrayList<>();

        public Post(int id, String title) { this.id = id; this.title = title; }
    }

    final class UserWithPosts {
        public User user;
        public List<Post> posts = new ArrayList<>();

        public UserWithPosts(User user) { this.user = user; }
    }

    /** Platform-provided configuration: the database URL and the pool size identical for every ORM. */
    final class Config {
        public final String url;
        public final int poolSize;

        public Config(String url, int poolSize) { this.url = url; this.poolSize = poolSize; }

        private volatile URI parsed;

        private URI uri() {
            URI u = parsed;
            if (u == null) {
                try {
                    u = URI.create(url);
                } catch (IllegalArgumentException e) {
                    throw new IllegalArgumentException("bad DATABASE_URL: " + url);
                }
                parsed = u;
            }
            return u;
        }

        /** postgres://user:pass@host:port/db -> jdbc:postgresql://host:port/db */
        public String jdbcUrl() {
            URI u = uri();
            int port = u.getPort() > 0 ? u.getPort() : 5432;
            String path = u.getPath() == null || u.getPath().isEmpty() ? "/" : u.getPath();
            return "jdbc:postgresql://" + u.getHost() + ":" + port + path;
        }

        public String user() {
            return credential(0);
        }

        public String password() {
            return credential(1);
        }

        private String credential(int index) {
            String info = uri().getUserInfo();
            if (info == null) {
                return "";
            }
            String[] parts = info.split(":", 2);
            return index < parts.length ? parts[index] : "";
        }
    }

    // ---------------------------------------------------------------- canonical SQL

    Map<String, Map<String, String>> QUERIES = loadQueries();
    Pattern RE_PLACEHOLDER = Pattern.compile("\\$\\d+");

    /**
     * The canonical statement (placeholders $1, $2, ...) of an ORM endpoint. ORMs that run a query
     * through their raw-SQL facility must use this text; the engine verifies against PostgreSQL
     * that every ORM executes the same queries.
     */
    static String sql(String endpoint, String name) {
        Map<String, String> stmts = QUERIES.get(endpoint);
        String sql = stmts == null ? null : stmts.get(name);
        if (sql == null) {
            throw new IllegalStateException("unknown canonical query " + endpoint + "/" + name);
        }
        return sql;
    }

    /** $1, $2, ... -> ? (canonical SQL uses each parameter once, in order). */
    static String qmarks(String sql) { return RE_PLACEHOLDER.matcher(sql).replaceAll("?"); }

    static Map<String, Map<String, String>> loadQueries() {
        try (InputStream in = Store.class.getResourceAsStream("/queries.json")) {
            if (in == null) {
                throw new IllegalStateException("queries.json not on the classpath");
            }
            String text = new String(in.readAllBytes(), StandardCharsets.UTF_8);
            Map<String, Object> doc = (Map<String, Object>) Json.parse(text);
            Map<String, Map<String, String>> out = new HashMap<>();
            for (Map.Entry<String, Object> ep : ((Map<String, Object>) doc.get("endpoints")).entrySet()) {
                Map<String, String> stmts = new HashMap<>();
                for (Object o : (List<Object>) ep.getValue()) {
                    Map<String, Object> stmt = (Map<String, Object>) o;
                    stmts.put((String) stmt.get("name"), (String) stmt.get("sql"));
                }
                out.put(ep.getKey(), stmts);
            }
            return out;
        } catch (Exception e) {
            throw new IllegalStateException("queries.json: " + e, e);
        }
    }
}
