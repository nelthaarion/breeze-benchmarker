'use strict';
const { Sequelize, DataTypes, QueryTypes } = require('sequelize');
const { sql, qmarks } = require('./harness');

async function create({ url, poolSize }) {
  const sequelize = new Sequelize(url, {
    dialect: 'postgres',
    logging: false,
    // idle: the default 10 s evicted connections that sat idle during a database reset; re-opening them cost the measured window
    pool: { max: poolSize, min: poolSize, idle: 24 * 60 * 60 * 1000, acquire: 30000 },
    define: { timestamps: false },
  });
  await sequelize.authenticate();

  const pk = { type: DataTypes.INTEGER, primaryKey: true, autoIncrement: true };
  const User = sequelize.define('User', {
    id: pk, name: DataTypes.TEXT, email: DataTypes.TEXT, country: DataTypes.STRING(2), age: DataTypes.INTEGER,
  }, { tableName: 'users' });
  const Post = sequelize.define('Post', {
    id: pk, user_id: DataTypes.INTEGER, title: DataTypes.TEXT, views: DataTypes.INTEGER,
  }, { tableName: 'posts' });
  const Comment = sequelize.define('Comment', {
    id: pk, post_id: DataTypes.INTEGER, body: DataTypes.TEXT,
  }, { tableName: 'comments' });
  const Scratch = sequelize.define('Scratch', {
    id: { type: DataTypes.INTEGER, primaryKey: true }, payload: DataTypes.TEXT,
  }, { tableName: 'scratch' });
  User.hasMany(Post, { foreignKey: 'user_id', as: 'posts' });
  Post.hasMany(Comment, { foreignKey: 'post_id', as: 'comments' });

  const userAttrs = ['id', 'name', 'email', 'country', 'age'];

  return {
    async single(id) {
      return User.findByPk(id, { attributes: userAttrs, raw: true });
    },
    async multiple(limit, offset) {
      return User.findAll({ attributes: userAttrs, order: [['id', 'ASC']], limit, offset, raw: true });
    },
    async complex(country, minViews) {
      const rows = await sequelize.query(qmarks(sql('orm_complex', 'top_posts')), {
        replacements: [minViews, country, 20],
        type: QueryTypes.SELECT,
      });
      return rows.map((r) => ({ id: r.id, title: r.title, views: r.views, author: r.author, commentCount: Number(r.comment_count) }));
    },
    async insert(u) {
      const row = await User.create(u, { returning: ['id'] });
      return row.id;
    },
    async bulkInsert(us) {
      // without `fields` Sequelize also lists "id" and sends DEFAULT for it in every row; PostgreSQL then plans a
      // different statement than the canonical multi-row insert (the SQL audit rejects it)
      const rows = await User.bulkCreate(us, { fields: ['name', 'email', 'country', 'age'], returning: ['id'] });
      return rows.length;
    },
    async update(userId) {
      const [count] = await Post.update({ views: sequelize.literal('views + 1') }, { where: { user_id: userId } });
      return count;
    },
    async remove(id) {
      return Scratch.destroy({ where: { id } });
    },
    async relations(userId) {
      const u = await User.findByPk(userId, {
        attributes: userAttrs,
        include: [{
          model: Post, as: 'posts', attributes: ['id', 'user_id', 'title'], separate: true, order: [['id', 'ASC']],
          include: [{ model: Comment, as: 'comments', attributes: ['id', 'post_id', 'body'], separate: true, order: [['id', 'ASC']] }],
        }],
      });
      if (!u) return null;
      const j = u.get({ plain: true });
      return {
        id: j.id, name: j.name, email: j.email, country: j.country, age: j.age,
        posts: j.posts.map((p) => ({ id: p.id, title: p.title, comments: p.comments.map((c) => ({ id: c.id, body: c.body })) })),
      };
    },
  };
}

module.exports = { create };
