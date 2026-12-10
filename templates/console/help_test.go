package console

import (
	"strings"
	"testing"
)

func TestHelpNamesWhatTheAppHas(t *testing.T) {
	got := Help("blog", "GetPost", "ListPosts")
	for _, want := range []string{
		"blog console", "ctx", `s.GetPost(ctx, "1")`, "s.ListPosts(ctx, 20)", "s.CreatePost(ctx, models.Post{...})",
		"q.ListPosts(ctx, 20)", "db.QueryRow(ctx,", "exit, quit or Ctrl-D", "Up and Down", ".bogie/console_history",
		"yaegi", "bogie runner script/NAME.go",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("help lacks %q:\n%s", want, got)
		}
	}
}

func TestHelpWithoutModelsSaysHowToMakeOne(t *testing.T) {
	got := Help("blog", "", "")
	if !strings.Contains(got, "bogie g model") || strings.Contains(got, "s.Get") {
		t.Errorf("help for an app with no models:\n%s", got)
	}
}
