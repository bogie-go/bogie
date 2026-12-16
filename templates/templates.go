// Package templates holds the embedded layout that `bogie new` renders.
//
// Files ending in .tmpl are text/template with scaffold.Vars; everything else
// is copied as is. A segment beginning with dot_ becomes a dotfile on output,
// because go:embed skips real dotfiles.
package templates

import (
	"embed"
	"encoding/base64"
)

// App is the generated application, rooted at "app".
//
//go:embed app
var App embed.FS

// Dev is what `bogie runner` and `bogie console` generate inside an app,
// under .bogie/, while they work: the runner's wrapper and the console host.
// console/repl.go, highlight.go, help.go and sqllog.go are the console's
// loop, its colors, its help text and its SQL log, kept as plain Go in their own package so the tool's tests run them;
// the console copies them beside the host with the package clause changed to
// main. Neither is ever part of the app proper.
//
//go:embed dev console/repl.go console/highlight.go console/help.go console/sqllog.go
var Dev embed.FS

// Channels is what `bogie g channel` writes: shared/ is the app/channels
// package the first channel adds (the hub, the broadcasters and their tests),
// channel.go.tmpl and channel_test.go.tmpl are one channel. Rendered with
// text/template, never part of an app until a channel is asked for.
//
//go:embed channels
var Channels embed.FS

// mascot is Bogie's mascot, a gopher and a red gem sharing a mine cart,
// sized for the welcome page. It travels inline as a data URI: no request
// leaves the page, and it works before the app has a static file in it.
//
//go:embed mascot.webp
var mascot []byte

// MascotDataURI is the mascot as an img src.
func MascotDataURI() string {
	return "data:image/webp;base64," + base64.StdEncoding.EncodeToString(mascot)
}
