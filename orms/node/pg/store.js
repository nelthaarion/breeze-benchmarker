'use strict';
const { Pool } = require('pg');
const { sql } = require('./harness');

async function create({ url, poolSize }) {
  const pool = new Pool({
    connectionString: url,
    max: poolSize,
    min: poolSize,
    idleTimeoutMillis: 0, // default 10 s: connections idle during a database reset were dropped and re-opened inside the measured window
  });
  const q = (text, params) => pool.query(text, params);
  const user = (r) => ({ id: r.id, name: r.name, email: r.email, country: r.country, age: r.age });

  return {
    async single(id) {
      const r = await q(sql('orm_single', 'user'), [id]);
      return r.rows[0] ? user(r.rows[0]) : null;
    },
    async multiple(limit, offset) {
      return (await q(sql('orm_multiple', 'users'), [limit, offset])).rows.map(user);
    },
    async complex(country, minViews) {
      const r = await q(sql('orm_complex', 'top_posts'), [minViews, country, 20]);
      return r.rows.map((x) => ({ id: x.id, title: x.title, views: x.views, author: x.author, commentCount: Number(x.comment_count) }));
    },
    async insert(u) {
      return (await q(sql('orm_insert', 'user'), [u.name, u.email, u.country, u.age])).rows[0].id;
    },
    async bulkInsert(us) {
      const params = us.flatMap((u) => [u.name, u.email, u.country, u.age]);
      return (await q(sql('orm_bulk_insert', 'users'), params)).rowCount;
    },
    async update(userId) {
      return (await q(sql('orm_update', 'bump_views'), [userId])).rowCount;
    },
    async remove(id) {
      return (await q(sql('orm_delete', 'scratch'), [id])).rowCount;
    },
    async relations(userId) {
      const u = (await q(sql('orm_relations', 'user'), [userId])).rows[0];
      if (!u) return null;
      const posts = (await q(sql('orm_relations', 'posts'), [userId])).rows.map((p) => ({ id: p.id, title: p.title, comments: [] }));
      const byId = new Map(posts.map((p) => [p.id, p]));
      const cs = await q(sql('orm_relations', 'comments'), posts.map((p) => p.id));
      for (const c of cs.rows) byId.get(c.post_id).comments.push({ id: c.id, body: c.body });
      return { ...user(u), posts };
    },
  };
}

module.exports = { create };
