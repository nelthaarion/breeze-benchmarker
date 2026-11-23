-- ORM applications connect as bench_app: DML on the four tables and nothing else.
-- No DDL, no triggers/functions/views/temp tables, no extensions, no superuser:
-- an implementation cannot move work into the database or cache results there.
CREATE ROLE bench_app LOGIN PASSWORD 'bench_app'
  NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS CONNECTION LIMIT 100;
REVOKE ALL ON DATABASE bench FROM PUBLIC;
GRANT CONNECT ON DATABASE bench TO bench_app;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO bench_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON users, posts, comments, scratch TO bench_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO bench_app;
ALTER ROLE bench_app SET statement_timeout = '30s';
