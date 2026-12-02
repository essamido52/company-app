package main

import "companyapp/app"

// Rafeeq: the friends' mini (models only, approval-gated). The flavor is set in
// code so a plain `go build ./cmd/rafeeq` always produces Rafeeq, and the
// release script also stamps it via ldflags.
func init() { app.Flavor = "rafeeq" }

func main() { app.Main() }
