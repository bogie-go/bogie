package commands

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// channelApp is a fresh `bogie new blog` with go get stubbed out, so the
// wiring can be checked without the module proxy. It returns the app's root
// and the modules go get was asked for.
func channelApp(t *testing.T) (string, *[]string) {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	var out bytes.Buffer
	if err := New([]string{"blog", "--skip-tidy", "--module=example.com/blog"}, &out); err != nil {
		t.Fatalf("new: %v\n%s", err, out.String())
	}
	var got []string
	saved := ensureModule
	ensureModule = func(_ string, _ io.Writer, module string) error {
		got = append(got, module)
		return nil
	}
	t.Cleanup(func() { ensureModule = saved })
	return filepath.Join(root, "blog"), &got
}

func exists(root, rel string) bool {
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
	return err == nil
}

// bogie new stays as it was: WebSockets are opt-in, so a new app has no
// app/channels and does not require coder/websocket itself.
func TestNewHasNoChannels(t *testing.T) {
	app, _ := channelApp(t)
	if exists(app, "app/channels") {
		t.Error("bogie new wrote app/channels")
	}
	direct, err := requiresDirectly(app, "github.com/coder/websocket")
	if err != nil || direct {
		t.Errorf("bogie new requires coder/websocket directly (err %v):\n%s", err, readFile(t, app, "go.mod"))
	}
	for _, rel := range []string{"app/application.go", "app/controllers/application.go", "app/controllers/routes.go"} {
		if strings.Contains(readFile(t, app, rel), "channels") {
			t.Errorf("%s mentions channels in a new app", rel)
		}
	}
}

// The first channel adds app/channels and wires the hub; the second adds only
// itself and leaves the shared files, edited or not, alone; destroy takes
// each channel's own files and lines and leaves the plumbing.
func TestChannelGenerateAndDestroy(t *testing.T) {
	app, modules := channelApp(t)
	var out bytes.Buffer
	if err := generateIn(app, []string{"channel", "chat"}, &out); err != nil {
		t.Fatalf("g channel chat: %v\n%s", err, out.String())
	}
	for _, rel := range []string{
		"app/channels/channels.go", "app/channels/hub.go", "app/channels/broadcaster.go", "app/channels/postgres.go",
		"app/channels/channels_suite_test.go", "app/channels/hub_test.go", "app/channels/broadcaster_test.go", "app/channels/postgres_test.go",
		"app/channels/chat_channel.go", "app/channels/chat_channel_test.go",
	} {
		if !exists(app, rel) {
			t.Errorf("%s was not written", rel)
		}
	}
	if len(*modules) != 1 || (*modules)[0] != websocketModule {
		t.Errorf("go get was asked for %v, want %s", *modules, websocketModule)
	}
	application := readFile(t, app, "app/application.go")
	for _, want := range []string{
		`"example.com/blog/app/channels"`,
		"server.Channels, err = channels.Start(ctx, cfg.Database.URL, log, channels.AllowAnyOrigin(cfg.Env == config.EnvDevelopment))\n\tif err != nil {\n\t\treturn nil, err\n\t}\n",
		"server.ChatChannel = channels.NewChatChannel(server.Channels, log)\n\t// bogie:wire",
		"func (a *Application) Close() {\n\t_ = a.Server.Channels.Close()\n\t// Recipe cleanup on shutdown, before the store closes.\n\t// bogie:close\n\tif a.Store != nil {",
	} {
		if !strings.Contains(application, want) {
			t.Errorf("app/application.go lacks %q:\n%s", want, application)
		}
	}
	server := readFile(t, app, "app/controllers/application.go")
	for _, want := range []string{"Channels    *channels.Hub", "ChatChannel *channels.ChatChannel", "// bogie:controllers"} {
		if !strings.Contains(server, want) {
			t.Errorf("app/controllers/application.go lacks %q:\n%s", want, server)
		}
	}
	if routes := readFile(t, app, "app/controllers/routes.go"); !strings.Contains(routes, "r.GET(\"/ws/chat\", gin.WrapH(s.ChatChannel))\n\t// bogie:routes") {
		t.Errorf("routes.go does not mount /ws/chat above the marker:\n%s", routes)
	}

	// The shared files are the app's now; a second channel must not touch them.
	hub := readFile(t, app, "app/channels/hub.go") + "\n// edited by hand\n"
	writeFile(t, app, "app/channels/hub.go", hub)
	out.Reset()
	if err := generateIn(app, []string{"channel", "live_scores"}, &out); err != nil {
		t.Fatalf("g channel live_scores: %v\n%s", err, out.String())
	}
	if got := readFile(t, app, "app/channels/hub.go"); got != hub {
		t.Error("the second channel rewrote hub.go")
	}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == "create" && !strings.Contains(f[1], "live_scores_channel") {
			t.Errorf("the second channel created %s", f[1])
		}
	}
	if strings.Count(readFile(t, app, "app/application.go"), "channels.Start(") != 1 {
		t.Error("the hub is started twice")
	}
	if strings.Count(readFile(t, app, "app/application.go"), "a.Server.Channels.Close()") != 1 {
		t.Error("the hub is closed twice")
	}
	if !strings.Contains(readFile(t, app, "app/controllers/routes.go"), `r.GET("/ws/live_scores", gin.WrapH(s.LiveScoresChannel))`) {
		t.Error("live_scores is not mounted")
	}

	// Running the same generator again is a no-op on the wiring.
	out.Reset()
	if err := generateIn(app, []string{"channel", "live_scores"}, &out); err != nil {
		t.Fatalf("g channel live_scores again: %v\n%s", err, out.String())
	}
	if strings.Count(readFile(t, app, "app/controllers/routes.go"), "/ws/live_scores") != 1 {
		t.Error("a second run mounted live_scores twice")
	}
	// The first channel's field is padded by now, gofmt lining it up with
	// LiveScoresChannel; it is still the same field.
	out.Reset()
	if err := generateIn(app, []string{"channel", "chat"}, &out); err != nil {
		t.Fatalf("g channel chat again: %v\n%s", err, out.String())
	}
	for rel, field := range map[string]string{"app/controllers/application.go": "*channels.ChatChannel", "app/application.go": "server.ChatChannel =", "app/controllers/routes.go": "/ws/chat"} {
		if n := strings.Count(readFile(t, app, rel), field); n != 1 {
			t.Errorf("%s has %q %d times after a second g channel chat", rel, field, n)
		}
	}

	out.Reset()
	if err := destroyIn(app, []string{"channel", "live_scores"}, &out); err != nil {
		t.Fatalf("d channel live_scores: %v\n%s", err, out.String())
	}
	for _, rel := range []string{"app/channels/live_scores_channel.go", "app/channels/live_scores_channel_test.go"} {
		if exists(app, rel) {
			t.Errorf("%s survived destroy", rel)
		}
	}
	for _, rel := range []string{"app/application.go", "app/controllers/application.go", "app/controllers/routes.go"} {
		if strings.Contains(readFile(t, app, rel), "LiveScores") {
			t.Errorf("%s still registers live_scores:\n%s", rel, readFile(t, app, rel))
		}
	}
	if !strings.Contains(readFile(t, app, "app/controllers/routes.go"), "/ws/chat") {
		t.Error("destroying live_scores unmounted chat")
	}
	if strings.Contains(out.String(), "stays") {
		t.Errorf("the plumbing note came while chat is still there:\n%s", out.String())
	}

	out.Reset()
	if err := destroyIn(app, []string{"channel", "chat"}, &out); err != nil {
		t.Fatalf("d channel chat: %v\n%s", err, out.String())
	}
	if exists(app, "app/channels/chat_channel.go") || !exists(app, "app/channels/hub.go") {
		t.Error("destroy should take chat's files and leave the plumbing")
	}
	if !strings.Contains(out.String(), "app/channels (the hub, the broadcasters) stays") {
		t.Errorf("no note that the plumbing stays:\n%s", out.String())
	}
	application = readFile(t, app, "app/application.go")
	if strings.Contains(application, "ChatChannel") || !strings.Contains(application, "channels.Start(") || !strings.Contains(application, "a.Server.Channels.Close()") {
		t.Errorf("after the last channel, the hub stays wired and the channel goes:\n%s", application)
	}
	// And the next channel uses the hub that is there.
	out.Reset()
	*modules = nil
	if err := generateIn(app, []string{"channel", "chat"}, &out); err != nil {
		t.Fatalf("g channel chat again: %v\n%s", err, out.String())
	}
	if strings.Count(readFile(t, app, "app/application.go"), "channels.Start(") != 1 {
		t.Error("the hub is started twice after a destroy and a generate")
	}
}

// --pretend reports the whole plan, the close line and go get included, and
// writes nothing.
func TestChannelPretendWritesNothing(t *testing.T) {
	app, modules := channelApp(t)
	before := treeBytes(t, app)
	var out bytes.Buffer
	if err := generateIn(app, []string{"channel", "chat", "--pretend"}, &out); err != nil {
		t.Fatalf("g channel chat --pretend: %v\n%s", err, out.String())
	}
	if diff := treeDiff(before, treeBytes(t, app)); diff != "" {
		t.Errorf("--pretend changed the app:\n%s", diff)
	}
	if len(*modules) != 0 {
		t.Errorf("--pretend ran go get %v", *modules)
	}
	for _, want := range []string{"app/channels/hub.go", "app/application.go: _ = a.Server.Channels.Close()", "go get " + websocketModule, `r.GET("/ws/chat"`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the plan lacks %q:\n%s", want, out.String())
		}
	}
}

// With Close gone from app/application.go there is nowhere to close the hub:
// a named error, and nothing written, as for a missing marker.
func TestChannelWithoutCloseWritesNothing(t *testing.T) {
	app, _ := channelApp(t)
	src := readFile(t, app, "app/application.go")
	writeFile(t, app, "app/application.go", strings.Replace(src, "func (a *Application) Close() {", "func (a *Application) Shutdown() {", 1))
	before := treeBytes(t, app)
	var out bytes.Buffer
	err := generateIn(app, []string{"channel", "chat"}, &out)
	if err == nil || !strings.Contains(err.Error(), "func (a *Application) Close() {") {
		t.Fatalf("err = %v, want one naming Close", err)
	}
	if diff := treeDiff(before, treeBytes(t, app)); diff != "" {
		t.Errorf("a refused channel changed the app:\n%s", diff)
	}
}

// A marker that is gone stops the first channel before any file is written,
// the hub's plumbing included.
func TestChannelWithoutAMarkerWritesNothing(t *testing.T) {
	app, _ := channelApp(t)
	src := readFile(t, app, "app/controllers/routes.go")
	writeFile(t, app, "app/controllers/routes.go", strings.Replace(src, "// bogie:routes", "", 1))
	before := treeBytes(t, app)
	var out bytes.Buffer
	if err := generateIn(app, []string{"channel", "chat"}, &out); err == nil || !strings.Contains(err.Error(), "bogie:routes") {
		t.Fatalf("err = %v, want one naming bogie:routes", err)
	}
	if diff := treeDiff(before, treeBytes(t, app)); diff != "" {
		t.Errorf("a refused channel changed the app:\n%s", diff)
	}
}

func TestRequiresDirectly(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module x\n\ngo 1.26.0\n\nrequire github.com/a/b v1.0.0\n\nrequire (\n\tgithub.com/c/d v1.2.0\n\tgithub.com/coder/websocket v1.8.15 // indirect\n)\n")
	for mod, want := range map[string]bool{"github.com/a/b": true, "github.com/c/d": true, "github.com/coder/websocket": false, "github.com/c": false} {
		if got, err := requiresDirectly(root, mod); err != nil || got != want {
			t.Errorf("requiresDirectly(%s) = %v, %v; want %v", mod, got, err, want)
		}
	}
}

// The channels have to compile in a real app, pass its linters' gofmt, and
// pass their own tests (the ones that need no database; bin/ci runs the
// Postgres ones, two servers over LISTEN/NOTIFY, against a real database);
// destroy has to leave the app compiling. The real go get, so this needs the
// module proxy, as the periodic job's test does.
func TestChannelAppBuildsAndTests(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated app")
	}
	root := t.TempDir()
	t.Chdir(root)
	var out bytes.Buffer
	if err := New([]string{"blog", "--module=example.com/blog"}, &out); err != nil {
		t.Fatalf("new: %v\n%s", err, out.String())
	}
	app := filepath.Join(root, "blog")
	for _, name := range []string{"chat", "live_scores"} {
		out.Reset()
		if err := generateIn(app, []string{"channel", name}, &out); err != nil {
			t.Fatalf("g channel %s: %v\n%s", name, err, out.String())
		}
	}
	if direct, err := requiresDirectly(app, "github.com/coder/websocket"); err != nil || !direct {
		t.Fatalf("go.mod does not require coder/websocket directly (err %v):\n%s", err, readFile(t, app, "go.mod"))
	}
	if !strings.Contains(readFile(t, app, "go.mod"), "github.com/coder/websocket v1.8.16") {
		t.Errorf("go.mod does not pin coder/websocket v1.8.16:\n%s", readFile(t, app, "go.mod"))
	}
	if err := goCmd(app, "build", "./..."); err != nil {
		t.Fatalf("build: %v", err)
	}
	if err := goCmd(app, "vet", "./..."); err != nil {
		t.Fatalf("vet: %v", err)
	}
	if dirty := gofmtDirty(app); dirty != "" {
		t.Fatalf("generated Go is not gofmt-clean:\n%s", dirty)
	}
	if err := goCmd(app, "test", "-race", "-count=1", "./app/channels", "-ginkgo.label-filter=!postgres"); err != nil {
		t.Fatalf("app/channels tests: %v", err)
	}
	for _, name := range []string{"live_scores", "chat"} {
		out.Reset()
		if err := destroyIn(app, []string{"channel", name}, &out); err != nil {
			t.Fatalf("d channel %s: %v\n%s", name, err, out.String())
		}
	}
	if err := goCmd(app, "build", "./..."); err != nil {
		t.Fatalf("build after destroy: %v", err)
	}
	if err := goCmd(app, "vet", "./..."); err != nil {
		t.Fatalf("vet after destroy: %v", err)
	}
}
