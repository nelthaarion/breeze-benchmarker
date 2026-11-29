-- Restores the dataset to its seeded state. Run by the engine before every Zrk invocation that
-- follows a mutating endpoint. psql var :scratch_rows = rows to refill (0 = leave `scratch` alone).
--
-- Insert endpoints can leave millions of rows behind when the machine is fast. Deleting them one by one
-- (each delete also fires foreign-key checks) took minutes, so when the table has grown a lot the three
-- data tables are TRUNCATEd (instant, leaves no dead tuples) and reloaded from a private copy of the seed.
-- The copy lives in schema bench_seed, which the unprivileged bench_app role cannot see.
-- Databases created before comments_user_idx existed (see 01-schema.sql) get it here. It makes the foreign-key check
-- behind DELETE FROM users an index lookup instead of a sequential scan of every comment per deleted user.
CREATE INDEX IF NOT EXISTS comments_user_idx ON comments(user_id);

SET synchronous_commit = off;       -- this session only: a reset needs no durability
SET maintenance_work_mem = '256MB';

CREATE SCHEMA IF NOT EXISTS bench_seed;
SELECT to_regclass('bench_seed.users') IS NULL AS need_seed \gset
\if :need_seed
  -- First reset: remember the seed. Benchmarks only ever add users above id 10000 and change posts.views,
  -- which is normalised below, so the seed is exactly what survives these filters.
  CREATE TABLE bench_seed.users    AS SELECT * FROM users WHERE id <= 10000;
  CREATE TABLE bench_seed.posts    AS SELECT * FROM posts;
  CREATE TABLE bench_seed.comments AS SELECT * FROM comments;
  UPDATE bench_seed.posts SET views = (id * 37) % 1000;
\endif

SELECT (COALESCE(max(id), 0) > 60000) AS heavy FROM users \gset
\if :heavy
  TRUNCATE users, posts, comments;
  INSERT INTO users    SELECT * FROM bench_seed.users;
  INSERT INTO posts    SELECT * FROM bench_seed.posts;
  INSERT INTO comments SELECT * FROM bench_seed.comments;
\else
  DELETE FROM users WHERE id > 10000;
\endif
SELECT setval('users_id_seq', 10000) AS reset_seq \gset
UPDATE posts SET views = (id * 37) % 1000 WHERE views <> (id * 37) % 1000;
SELECT (:scratch_rows > 0) AS refill \gset
\if :refill
  TRUNCATE scratch;
  INSERT INTO scratch (id, payload) SELECT g, 'x' FROM generate_series(1, :scratch_rows) g;
\endif
-- VACUUM (not just ANALYZE) also after a reload: it sets the hint bits and the visibility map, otherwise the first readers
-- of the measured window pay for that (and dirty every page) while the ORM is being timed.
\if :heavy
  VACUUM (ANALYZE) users, posts, comments, scratch;
\else
  VACUUM (ANALYZE) users, posts, scratch;
\endif
-- Flush the dirty pages and WAL this reset produced, so the checkpointer is idle when the next load starts (needs
-- superuser or pg_checkpoint; skipped silently otherwise).
SELECT EXISTS (SELECT 1 FROM pg_roles r WHERE r.rolname = current_user AND (r.rolsuper OR EXISTS (
  SELECT 1 FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid WHERE m.member = r.oid AND g.rolname = 'pg_checkpoint'))) AS can_checkpoint \gset
\if :can_checkpoint
  CHECKPOINT;
\endif
