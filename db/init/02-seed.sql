-- Deterministic dataset: 10k users, 100k posts (10 per user), 300k comments (3 per post).
-- engine/internal/spec/spec.go mirrors these formulas to validate responses.
INSERT INTO users (id, name, email, country, age, created_at)
SELECT g, 'User ' || g, 'user' || g || '@example.com',
       (ARRAY['NL','US','DE','FR','GB'])[1 + g % 5], 18 + g % 60,
       timestamptz '2024-01-01 00:00:00+00' + g * interval '1 minute'
FROM generate_series(1, 10000) g;
SELECT setval('users_id_seq', 10000);

INSERT INTO posts (id, user_id, title, body, views, published, created_at)
SELECT g, 1 + (g - 1) % 10000, 'Post ' || g, repeat('lorem ipsum ', 20),
       (g * 37) % 1000, g % 4 <> 0,
       timestamptz '2024-01-01 00:00:00+00' + g * interval '1 second'
FROM generate_series(1, 100000) g;
SELECT setval('posts_id_seq', 100000);

INSERT INTO comments (id, post_id, user_id, body)
SELECT g, 1 + (g - 1) % 100000, 1 + (g * 7) % 10000, 'Comment ' || g
FROM generate_series(1, 300000) g;
SELECT setval('comments_id_seq', 300000);
ANALYZE;
