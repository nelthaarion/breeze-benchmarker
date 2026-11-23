export default {
  GET: ({ headers }) => {
    const id = headers['x-bench-id'];
    return { statusCode: 200, headers: { 'x-echo-id': id, 'content-type': 'application/json' }, body: JSON.stringify({ id, name: headers['x-bench-name'] }) };
  },
};
