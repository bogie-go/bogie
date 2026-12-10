# script/

One-off Go scripts for `bogie runner`: a backfill, a report, a data fix.

    bogie g script backfill_slugs        # writes script/backfill_slugs.go
    bogie runner script/backfill_slugs.go

Each file starts with `//go:build ignore`, so `go build ./...`, `go vet ./...`,
`go test ./...` and golangci-lint never see it, and has a `package main` line,
so `gofmt -l .` (the lint step) can read it. The runner supplies what a script
uses: `ctx`, `s` (the store), `q`, `db`, and the common imports. The editor will
not know those names; that is the price of a script that is not part of the app.

`bogie runner FILE` runs a file from anywhere (`/tmp/x.go` too), and a file with
no package clause works there as well; only a file kept in this directory needs
the header and the package line.
