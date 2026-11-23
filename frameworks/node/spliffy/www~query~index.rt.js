export default {
  GET: ({ url }) => ({ name: url.query.name, age: Number.parseInt(url.query.age, 10) || 0 }),
};
