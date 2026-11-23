package main

// Injected by the platform as zz_main.go. The ORM contributes NewStore; everything else
// (HTTP server, routing, parameter parsing, JSON) is the shared harness.

import "bench/harness"

func main() { harness.Run(NewStore) }
