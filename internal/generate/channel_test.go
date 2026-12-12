package generate

import (
	"go/format"
	"strings"
	"testing"
)

// The first channel brings app/channels with it, and its wiring: the hub as
// a field and started at boot, then the channel's own three lines.
func TestChannelFirst(t *testing.T) {
	files, wires, err := Channel("example.com/blog", "chat", true)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "channel_chat_first", files)
	for _, f := range files {
		if !strings.HasSuffix(f.Path, ".go") {
			continue
		}
		if _, err := format.Source([]byte(f.Content)); err != nil {
			t.Errorf("%s does not parse: %v", f.Path, err)
		}
		if strings.Contains(f.Content, "{{") {
			t.Errorf("%s has an unrendered template action", f.Path)
		}
	}
	want := []string{
		"Channels *channels.Hub",
		"server.Channels, err = channels.Start(ctx, cfg.Database.URL, log, channels.AllowAnyOrigin(cfg.Env == config.EnvDevelopment))\n\tif err != nil {\n\t\treturn nil, err\n\t}",
		"ChatChannel *channels.ChatChannel",
		"server.ChatChannel = channels.NewChatChannel(server.Channels, log)",
		`r.GET("/ws/chat", gin.WrapH(s.ChatChannel))`,
	}
	if len(wires) != len(want) {
		t.Fatalf("got %d wires, want %d: %+v", len(wires), len(want), wires)
	}
	for i, w := range wires {
		if w.Line != want[i] {
			t.Errorf("wire %d = %q, want %q", i, w.Line, want[i])
		}
	}
}

// A later channel is its own two files and three lines, nothing shared.
func TestChannelLater(t *testing.T) {
	files, wires, err := Channel("example.com/blog", "live_scores", false)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "channel_live_scores", files)
	if len(files) != 2 || files[0].Path != "app/channels/live_scores_channel.go" || files[1].Path != "app/channels/live_scores_channel_test.go" {
		t.Errorf("files = %v", paths(files))
	}
	if len(wires) != 3 {
		t.Fatalf("wires = %+v", wires)
	}
	if wires[2].Line != `r.GET("/ws/live_scores", gin.WrapH(s.LiveScoresChannel))` {
		t.Errorf("route = %q", wires[2].Line)
	}
	// destroy finds each line again by its prefix.
	for i, p := range ChannelWirePrefixes("live_scores") {
		if p.File != wires[i].File || !strings.HasPrefix(wires[i].Line, p.Line) {
			t.Errorf("prefix %q in %s does not match %q in %s", p.Line, p.File, wires[i].Line, wires[i].File)
		}
	}
}

func TestChannelRejectsABadName(t *testing.T) {
	for _, name := range []string{"Chat", "chat-room", "9chat", ""} {
		if _, _, err := Channel("example.com/blog", name, true); err == nil {
			t.Errorf("Channel(%q) accepted", name)
		}
	}
}

func paths(files []File) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Path)
	}
	return out
}
