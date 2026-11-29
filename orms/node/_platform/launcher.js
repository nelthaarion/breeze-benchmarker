'use strict';
// Direct ORM mode owns one Store and one database pool per implementation.
// Do not cluster: a control request must drive the complete declared pool/concurrency.
require('./server.js');
