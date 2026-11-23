'use strict';
// Platform-owned entry point: the ORM contributes store.js, everything else is harness.js.
const { run } = require('./harness');
const store = require('./store');

run(store.create).catch((err) => {
  console.error(err);
  process.exit(1);
});
