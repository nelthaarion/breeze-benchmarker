import java.util.ArrayList;
import java.util.List;

import org.hibernate.Session;
import org.hibernate.SessionFactory;
import org.hibernate.boot.MetadataSources;
import org.hibernate.boot.registry.StandardServiceRegistryBuilder;
import org.hibernate.service.ServiceRegistry;

/**
 * Hibernate ORM data-access layer for the bench contract: the native API (em.find, HQL selects
 * with pagination, HQL bulk update/delete, projection queries for the relations graph) for
 * single/multiple/update/delete/relations. The correlated-subquery join, the generated-key INSERT
 * (Hibernate's identity path fetches the key through RETURNING * instead of RETURNING id) and the
 * multi-row INSERT run through createNativeQuery with the canonical SQL.
 */
public class Store implements bench.Store {

    private final SessionFactory factory;

    public static Store create(bench.Store.Config cfg) {
        ServiceRegistry registry = new StandardServiceRegistryBuilder()
                .applySetting("hibernate.connection.url", cfg.jdbcUrl())
                .applySetting("hibernate.connection.user", cfg.user())
                .applySetting("hibernate.connection.password", cfg.password())
                .applySetting("hibernate.connection.pool_size", String.valueOf(cfg.poolSize))
                .applySetting("hibernate.show_sql", "false")
                .applySetting("hibernate.format_sql", "false")
                .build();
        try {
            SessionFactory factory = new MetadataSources(registry)
                    .addAnnotatedClass(UserEntity.class)
                    .addAnnotatedClass(PostEntity.class)
                    .addAnnotatedClass(CommentEntity.class)
                    .addAnnotatedClass(ScratchEntity.class)
                    .buildMetadata()
                    .buildSessionFactory();
            return new Store(factory);
        } catch (Exception e) {
            throw new IllegalStateException("hibernate bootstrap: " + e, e);
        }
    }

    private Store(SessionFactory factory) {
        this.factory = factory;
    }

    @Override
    public User single(int id) {
        try (Session em = factory.openSession()) {
            UserEntity u = em.find(UserEntity.class, id);
            return u == null ? null : toUser(u);
        }
    }

    @Override
    public List<User> multiple(int limit, int offset) {
        try (Session em = factory.openSession()) {
            List<User> out = new ArrayList<>();
            for (Object o : em.createQuery("from UserEntity order by id", UserEntity.class)
                    .setFirstResult(offset).setMaxResults(limit).getResultList()) {
                out.add(toUser((UserEntity) o));
            }
            return out;
        }
    }

    @Override
    public List<ComplexRow> complex(String country, int minViews) {
        String sql = bench.Store.qmarks(bench.Store.sql("orm_complex", "top_posts"));
        try (Session em = factory.openSession()) {
            List<?> rows = em.createNativeQuery(sql)
                    .setParameter(1, minViews).setParameter(2, country).setParameter(3, 20)
                    .getResultList();
            List<ComplexRow> out = new ArrayList<>();
            for (Object o : rows) {
                Object[] r = (Object[]) o;
                out.add(new ComplexRow(((Number) r[0]).intValue(), (String) r[1],
                        ((Number) r[2]).intValue(), (String) r[3], ((Number) r[4]).intValue()));
            }
            return out;
        }
    }

    @Override
    public int insert(NewUser u) {
        String sql = bench.Store.qmarks(bench.Store.sql("orm_insert", "user"));
        try (Session em = factory.openSession()) {
            em.beginTransaction();
            Number id = (Number) em.createNativeQuery(sql)
                    .setParameter(1, u.name).setParameter(2, u.email)
                    .setParameter(3, u.country).setParameter(4, u.age)
                    .getSingleResult();
            em.getTransaction().commit();
            return id.intValue();
        }
    }

    @Override
    public int bulkInsert(List<NewUser> us) {
        String sql = bench.Store.qmarks(bench.Store.sql("orm_bulk_insert", "users"));
        try (Session em = factory.openSession()) {
            em.beginTransaction();
            org.hibernate.query.Query<?> q = em.createNativeQuery(sql);
            int param = 1;
            for (NewUser u : us) { // one statement, 40 bound parameters, like the canonical SQL
                q.setParameter(param++, u.name)
                        .setParameter(param++, u.email)
                        .setParameter(param++, u.country)
                        .setParameter(param++, u.age);
            }
            int n = q.executeUpdate();
            em.getTransaction().commit();
            return n;
        }
    }

    @Override
    public long update(int userId) {
        try (Session em = factory.openSession()) {
            em.beginTransaction();
            int n = em.createQuery("update PostEntity p set p.views = p.views + 1 where p.userId = :uid")
                    .setParameter("uid", userId)
                    .executeUpdate();
            em.getTransaction().commit();
            return n;
        }
    }

    @Override
    public long delete(int id) {
        try (Session em = factory.openSession()) {
            em.beginTransaction();
            int n = em.createQuery("delete from ScratchEntity s where s.id = :id")
                    .setParameter("id", id)
                    .executeUpdate();
            em.getTransaction().commit();
            return n;
        }
    }

    @Override
    public UserWithPosts relations(int userId) {
        try (Session em = factory.openSession()) {
            UserEntity u = em.find(UserEntity.class, userId);
            if (u == null) {
                return null;
            }
            UserWithPosts out = new UserWithPosts(toUser(u));
            List<Object[]> posts = em.createQuery(
                            "select p.id, p.userId, p.title from PostEntity p where p.userId = :uid order by p.id",
                            Object[].class)
                    .setParameter("uid", userId)
                    .getResultList();
            List<Integer> ids = new ArrayList<>();
            for (Object[] p : posts) {
                ids.add(((Number) p[0]).intValue());
            }
            List<Object[]> comments = em.createQuery(
                            "select c.id, c.postId, c.body from CommentEntity c where c.postId in :ids order by c.id",
                            Object[].class)
                    .setParameter("ids", ids)
                    .getResultList();
            java.util.Map<Integer, List<bench.Store.Comment>> byPost = new java.util.HashMap<>();
            for (Object[] c : comments) {
                byPost.computeIfAbsent(((Number) c[1]).intValue(), k -> new ArrayList<>())
                        .add(new bench.Store.Comment(((Number) c[0]).intValue(), (String) c[2]));
            }
            for (Object[] p : posts) {
                bench.Store.Post hp = new bench.Store.Post(((Number) p[0]).intValue(), (String) p[2]);
                hp.comments.addAll(byPost.getOrDefault(((Number) p[0]).intValue(), new ArrayList<>()));
                out.posts.add(hp);
            }
            return out;
        }
    }

    private static User toUser(UserEntity u) {
        return new User(u.id, u.name, u.email, u.country, u.age);
    }

    // ---------------------------------------------------------------- entities

    /** Column order matters: the audit fingerprints the SELECT column list. */
    @jakarta.persistence.Entity
    @jakarta.persistence.Table(name = "users")
    public static class UserEntity {
        @jakarta.persistence.Id
        public Integer id;
        public String name;
        public String email;
        public String country;
        public Integer age;
    }

    @jakarta.persistence.Entity
    @jakarta.persistence.Table(name = "posts")
    public static class PostEntity {
        @jakarta.persistence.Id
        public Integer id;
        public Integer userId;
        public String title;
        public Integer views;
    }

    @jakarta.persistence.Entity
    @jakarta.persistence.Table(name = "comments")
    public static class CommentEntity {
        @jakarta.persistence.Id
        public Integer id;
        public Integer postId;
        public String body;
    }

    @jakarta.persistence.Entity
    @jakarta.persistence.Table(name = "scratch")
    public static class ScratchEntity {
        @jakarta.persistence.Id
        public Integer id;
        public String payload;
    }
}
