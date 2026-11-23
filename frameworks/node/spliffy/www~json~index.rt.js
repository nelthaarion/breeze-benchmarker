const num = (v) => Number.parseInt(v, 10) || 0;
export default {
  GET: () => ({ message: 'Hello, World!' }),
  POST: ({ body }) => {
    let sum = 0;
    for (let i = 0; i < body.values.length; i++) sum += body.values[i];
    return { name: body.name, count: body.values.length, sum };
  },
};
