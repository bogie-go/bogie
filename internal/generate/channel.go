package generate

import (
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"text/template"

	"github.com/bogie-go/bogie/templates"
)

// ChannelCloseAnchor is the line in app/application.go that the hub's close
// goes below, and ChannelCloseLine that close. There is no marker in Close;
// the function's own first line is as stable as one, and a generator that
// cannot find it stops before writing anything.
const (
	ChannelCloseAnchor = "func (a *Application) Close() {"
	ChannelCloseLine   = "_ = a.Server.Channels.Close()"
)

// ChannelPath is where a channel answers: /ws/chat for chat.
func ChannelPath(name string) string { return "/ws/" + name }

// Channel writes app/channels/<name>_channel.go, a WebSocket endpoint, and
// its test, with the three lines that register it: a field on the root
// Server, its construction in app/application.go and its mount in
// routes.go. first adds what the first channel needs and every later one
// shares: the rest of app/channels (the Hub, the Broadcaster over Postgres
// LISTEN/NOTIFY, an in-memory one for tests, their tests), the Channels
// field on the Server, and the lines that start the hub at boot. The close
// in Application.Close and the coder/websocket requirement are the caller's,
// since neither is a marker line.
func Channel(module, name string, first bool) ([]File, []Wire, error) {
	if !namePattern.MatchString(name) {
		return nil, nil, fmt.Errorf("%q is not a channel name: lowercase letters, digits and underscores", name)
	}
	vars := channelVars{Module: module, Name: name, Type: Camel(name), Path: ChannelPath(name)}
	var files []File
	var wires []Wire
	importChannels := module + "/app/channels"
	if first {
		shared, err := renderChannelDir("channels/shared", vars)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, shared...)
		wires = append(wires,
			Wire{File: "app/controllers/application.go", Marker: "controllers", Line: "Channels *channels.Hub", Import: importChannels},
			Wire{File: "app/application.go", Marker: "wire", Import: importChannels, Line: "server.Channels, err = channels.Start(ctx, cfg.Database.URL, log, channels.AllowAnyOrigin(cfg.Env == config.EnvDevelopment))\n" +
				"\tif err != nil {\n\t\treturn nil, err\n\t}"},
		)
	}
	for _, f := range []struct{ tmpl, path string }{
		{"channels/channel.go.tmpl", ChannelFile(name)},
		{"channels/channel_test.go.tmpl", ChannelTestFile(name)},
	} {
		content, err := renderChannel(f.tmpl, vars)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, File{Path: f.path, Content: content})
	}
	wires = append(wires,
		Wire{File: "app/controllers/application.go", Marker: "controllers", Line: vars.Type + "Channel *channels." + vars.Type + "Channel", Import: importChannels},
		Wire{File: "app/application.go", Marker: "wire", Line: "server." + vars.Type + "Channel = channels.New" + vars.Type + "Channel(server.Channels, log)", Import: importChannels},
		Wire{File: "app/controllers/routes.go", Marker: "routes", Line: fmt.Sprintf("r.GET(%q, gin.WrapH(s.%sChannel))", vars.Path, vars.Type)},
	)
	return files, wires, nil
}

// ChannelFile and ChannelTestFile are one channel's two files.
func ChannelFile(name string) string     { return "app/channels/" + name + "_channel.go" }
func ChannelTestFile(name string) string { return "app/channels/" + name + "_channel_test.go" }

// ChannelHubFile is the file whose presence says an app has app/channels.
const ChannelHubFile = "app/channels/hub.go"

// ChannelWirePrefixes are the three lines destroy removes. The shared
// plumbing stays, as app/jobs stays after the last job.
func ChannelWirePrefixes(name string) []Wire {
	typ := Camel(name)
	return []Wire{
		{File: "app/controllers/application.go", Line: typ + "Channel *channels." + typ + "Channel"},
		{File: "app/application.go", Line: "server." + typ + "Channel = "},
		{File: "app/controllers/routes.go", Line: fmt.Sprintf("r.GET(%q,", ChannelPath(name))},
	}
}

type channelVars struct {
	Module, Name, Type, Path string
}

func renderChannel(name string, vars channelVars) (string, error) {
	src, err := fs.ReadFile(templates.Channels, name)
	if err != nil {
		return "", err
	}
	tmpl, err := template.New(path.Base(name)).Parse(string(src))
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	var b bytes.Buffer
	if err := tmpl.Execute(&b, vars); err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return b.String(), nil
}

// renderChannelDir renders every template in dir into app/channels, in a
// stable order (fs.ReadDir sorts by name).
func renderChannelDir(dir string, vars channelVars) ([]File, error) {
	entries, err := fs.ReadDir(templates.Channels, dir)
	if err != nil {
		return nil, err
	}
	var files []File
	for _, e := range entries {
		content, err := renderChannel(dir+"/"+e.Name(), vars)
		if err != nil {
			return nil, err
		}
		files = append(files, File{Path: "app/channels/" + strings.TrimSuffix(e.Name(), ".tmpl"), Content: content})
	}
	return files, nil
}
