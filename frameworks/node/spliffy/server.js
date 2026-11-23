'use strict';
const path = require('node:path');

(async () => {
  const { default: spliffy } = await import('@srfnstack/spliffy');
  spliffy({ routeDir: path.join(__dirname, 'www'), port: Number(process.env.PORT || 8080), logAccess: false });
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
