const TAGS = ['a', 'b', 'c'];
export default {
  GET: ({ url }) => {
    let n = Number.parseInt(url.query.n, 10);
    const seed = Number.parseInt(url.query.seed, 10) || 0;
    if (!(n >= 0 && n <= 1000000)) n = 0;
    const items = new Array(n);
    for (let i = 0; i < n; i++) items[i] = { id: i, name: `item-${i}`, value: seed + 2 * i, tags: TAGS };
    return items;
  },
};
