export default {
  GET: ({ pathParameters }) => ({ id: Number.parseInt(pathParameters.id, 10) || 0 }),
};
