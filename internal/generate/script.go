package generate

import "fmt"

// Script writes script/<name>.go, a file for `bogie runner`. It is not wired
// anywhere: a script is run by hand, so there is no marker to register it
// above. The //go:build ignore line is what keeps Go's own tools (build, vet,
// list, golangci-lint, test) from ever seeing it, and the package clause is
// what keeps `gofmt -l .` (the app's lint step) from rejecting it.
func Script(name string) ([]File, error) {
	if !namePattern.MatchString(name) {
		return nil, fmt.Errorf("%q is not a script name: lowercase letters, digits and underscores", name)
	}
	return []File{{Path: "script/" + name + ".go", Content: scriptFile(name)}}, nil
}

func scriptFile(name string) string {
	return fmt.Sprintf(`//go:build ignore

package main

// Run with: bogie runner script/%[1]s.go
//
// Declared for you: ctx, s (the store), q (the sqlc queries) and db (the
// pool). Imported for you: context, errors, fmt, maps, os, slices, strconv,
// strings, time, models, adapter, sqlc and pgtype; add your own imports here
// and they are merged in.
func run() error {
	// TODO: s.ListPosts(ctx, 20), and whatever else this script is for.
	fmt.Println("%[1]s: nothing to do yet")
	return nil
}
`, name)
}
