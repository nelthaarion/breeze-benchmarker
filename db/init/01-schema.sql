-- Identical schema for every ORM implementation.
CREATE EXTENSION IF NOT EXISTS pg_stat_statements;   -- the database is the trusted witness of what ORMs execute

CREATE TABLE users (
  id         serial PRIMARY KEY,
  name       text        NOT NULL,
  email      text        NOT NULL UNIQUE,
  country    char(2)     NOT NULL,
  age        int         NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE posts (
  id         serial PRIMARY KEY,
  user_id    int         NOT NULL REFERENCES users(id),
  title      text        NOT NULL,
  body       text        NOT NULL,
  views      int         NOT NULL,
  published  boolean     NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE comments (
  id      serial PRIMARY KEY,
  post_id int  NOT NULL REFERENCES posts(id),
  user_id int  NOT NULL REFERENCES users(id),
  body    text NOT NULL
);
-- Rows consumed by DELETE /orm/delete. Refilled by db/reset.sql.
CREATE TABLE scratch (
  id      int PRIMARY KEY,
  payload text NOT NULL
);
CREATE INDEX posts_user_idx       ON posts(user_id);
CREATE INDEX posts_pub_views_idx  ON posts(published, views DESC);
CREATE INDEX comments_post_idx    ON comments(post_id);
-- comments.user_id is a foreign key to users(id). Without this index every DELETE of a user (the reset after the
-- insert endpoints) sequentially scans all 300k comments once per deleted row, which made resets take minutes.
CREATE INDEX comments_user_idx    ON comments(user_id);
CREATE INDEX users_country_idx    ON users(country);
