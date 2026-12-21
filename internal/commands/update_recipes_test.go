package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bogie-go/bogie/internal/markers"
)

func TestEnsureRecipeSlotsInsertsMissingMarkers(t *testing.T) {
	app := []byte(`package app

func NewApplication(ctx context.Context) (*Application, error) {
	core, err := Boot(ctx, os.Stderr)
	if err != nil {
		return nil, err
	}
	return nil, nil
}

func (a *Application) Close() {
	_ = a.Server.Channels.Close()
	if a.Store != nil {
		a.Store.Close()
	}
}
`)
	got := string(ensureRecipeSlots("app/application.go", app))
	for _, want := range []string{
		"var bootOpts []BootOption",
		"// bogie:boot",
		bootCallNew,
		channelClose,
		"// bogie:close",
		storeCloseGuard,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("application.go missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, bootCallOld+"\n") {
		t.Errorf("old Boot call still present:\n%s", got)
	}
	closeAt := strings.Index(got, channelClose)
	slotAt := strings.Index(got, "// bogie:close")
	storeAt := strings.Index(got, storeCloseGuard)
	if closeAt < 0 || slotAt < 0 || storeAt < 0 || closeAt >= slotAt || slotAt >= storeAt {
		t.Errorf("close order want channels, then bogie:close, then the store:\n%s", got)
	}
	if again := ensureRecipeSlots("app/application.go", []byte(got)); !bytes.Equal(again, []byte(got)) {
		t.Error("ensureRecipeSlots on application.go is not idempotent")
	}

	routes := []byte(`package controllers

func (s *Server) SetupRoutes() {
	r := s.Router

	r.Use(
		middlewares.RequestID(),
		middlewares.Recover(s.Log),
		middlewares.Logger(s.Log),
	)

	r.GET("/healthz", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	// bogie:routes
}
`)
	gotRoutes := string(ensureRecipeSlots("app/controllers/routes.go", routes))
	if !strings.Contains(gotRoutes, "// bogie:middleware") {
		t.Errorf("routes.go missing bogie:middleware:\n%s", gotRoutes)
	}
	useEnd := strings.Index(gotRoutes, "\t)\n")
	slot := strings.Index(gotRoutes, "// bogie:middleware")
	health := strings.Index(gotRoutes, `r.GET("/healthz"`)
	if useEnd < 0 || slot < 0 || health < 0 || useEnd >= slot || slot >= health {
		t.Errorf("middleware slot want after core middleware and before /healthz:\n%s", gotRoutes)
	}
	if again := ensureRecipeSlots("app/controllers/routes.go", []byte(gotRoutes)); !bytes.Equal(again, []byte(gotRoutes)) {
		t.Error("ensureRecipeSlots on routes.go is not idempotent")
	}
}

func TestResolveCloseSlotConflictKeepsChannelsAndMarker(t *testing.T) {
	conflicted := []byte(`func (a *Application) Close() {
<<<<<<< yours
	_ = a.Server.Channels.Close()
=======
	// Recipe cleanup on shutdown, before the store closes.
	// bogie:close
>>>>>>> bogie v1.3.0
	if a.Store != nil {
		a.Store.Close()
	}
}
`)
	got, ok := resolveCloseSlotConflict(conflicted)
	if !ok {
		t.Fatal("close-slot conflict was not resolved")
	}
	if hasConflictMarkers(got) {
		t.Fatalf("conflict markers remain:\n%s", got)
	}
	s := string(got)
	if !strings.Contains(s, channelClose) || !strings.Contains(s, "// bogie:close") {
		t.Fatalf("resolved Close lost the hub close or the marker:\n%s", s)
	}
}

func TestResolveCloseSlotConflictLeavesOtherHunks(t *testing.T) {
	conflicted := []byte(`func NewApplication() {
<<<<<<< yours
	core, err := Boot(ctx, os.Stderr)
=======
	var bootOpts []BootOption
	// bogie:boot
	core, err := Boot(ctx, os.Stderr, bootOpts...)
>>>>>>> bogie v1.3.0
}
`)
	if _, ok := resolveCloseSlotConflict(conflicted); ok {
		t.Fatal("a Boot conflict was resolved as if it were the close slot")
	}
}

func TestMergeChannelCloseKeepsHubAndAddsRecipeSlots(t *testing.T) {
	base := []byte(`package app

func NewApplication(ctx context.Context) (*Application, error) {
	core, err := Boot(ctx, os.Stderr)
	if err != nil {
		return nil, err
	}
	return nil, nil
}

func (a *Application) Close() {
	if a.Store != nil {
		a.Store.Close()
	}
}
`)
	ours := []byte(`package app

func NewApplication(ctx context.Context) (*Application, error) {
	core, err := Boot(ctx, os.Stderr)
	if err != nil {
		return nil, err
	}
	server.Channels, err = channels.Start(ctx, cfg.Database.URL, log)
	return nil, nil
}

func (a *Application) Close() {
	_ = a.Server.Channels.Close()
	if a.Store != nil {
		a.Store.Close()
	}
}
`)
	theirs := []byte(`package app

func NewApplication(ctx context.Context) (*Application, error) {
	// Recipes append BootOptions here, before Boot opens the database pool.
	var bootOpts []BootOption
	// bogie:boot
	core, err := Boot(ctx, os.Stderr, bootOpts...)
	if err != nil {
		return nil, err
	}
	return nil, nil
}

func (a *Application) Close() {
	// Recipe cleanup on shutdown, before the store closes.
	// bogie:close
	if a.Store != nil {
		a.Store.Close()
	}
}
`)
	merged, n, err := mergeFile(ours, base, theirs, "v1.2.1", "v1.3.0")
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("expected a Close() conflict between the hub close and bogie:close")
	}
	results := applyRecipeSlots([]result{{path: "app/application.go", op: opConflict, content: merged}}, map[string][]byte{"app/application.go": ours})
	if len(results) != 1 || results[0].op != opMerged || results[0].content == nil {
		t.Fatalf("applyRecipeSlots = %+v", results[0])
	}
	got := string(results[0].content)
	if hasConflictMarkers(results[0].content) {
		t.Fatalf("conflict markers remain:\n%s", got)
	}
	for _, want := range []string{"// bogie:boot", bootCallNew, "channels.Start", channelClose, "// bogie:close"} {
		if !strings.Contains(got, want) {
			t.Errorf("merged application.go missing %q:\n%s", want, got)
		}
	}
}

func TestNewAppHasRecipeSlotsAndDoctorChecksThem(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	if err := New([]string{"blog", "--skip-tidy", "--module=example.com/blog"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(root, "blog")
	application := readFile(t, app, "app/application.go")
	routes := readFile(t, app, "app/controllers/routes.go")
	for _, want := range []string{"var bootOpts []BootOption", "// bogie:boot", bootCallNew, "// bogie:close"} {
		if !strings.Contains(application, want) {
			t.Errorf("new app/application.go missing %q", want)
		}
	}
	if !strings.Contains(routes, "// bogie:middleware") {
		t.Error("new app/controllers/routes.go missing bogie:middleware")
	}
	boot := readFile(t, app, "app/boot.go")
	store := readFile(t, app, "db/adapter/store.go")
	wantObs := "func WithQueryObserver(fn func(ctx context.Context, sql string, args []any, d time.Duration, err error))"
	if !strings.Contains(boot, wantObs) {
		t.Error("new app/boot.go missing WithQueryObserver with the recipe callback signature")
	}
	if !strings.Contains(store, wantObs) {
		t.Error("new db/adapter/store.go missing WithQueryObserver with the recipe callback signature")
	}
	if err := markers.Check([]byte(application), "app/application.go", "boot"); err != nil {
		t.Error(err)
	}
	if err := markers.Check([]byte(application), "app/application.go", "close"); err != nil {
		t.Error(err)
	}
	if err := markers.Check([]byte(routes), "app/controllers/routes.go", "middleware"); err != nil {
		t.Error(err)
	}

	t.Chdir(app)
	writeFile(t, app, "app/application.go", strings.Replace(application, "\t// bogie:boot\n", "", 1))
	var out bytes.Buffer
	err := Doctor(nil, &out)
	if err == nil || !strings.Contains(out.String(), "bogie:boot") {
		t.Fatalf("doctor without bogie:boot: err=%v\n%s", err, out.String())
	}
}

func TestGeneratedRecipeSlotsMatchEnsureText(t *testing.T) {
	app, err := os.ReadFile("../../templates/app/app/application.go.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	routes, err := os.ReadFile("../../templates/app/app/controllers/routes.go.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{bootSlot, closeSlot, "// bogie:boot", "// bogie:close"} {
		if !bytes.Contains(app, []byte(want)) {
			t.Errorf("application.go.tmpl missing %q", want)
		}
	}
	if !bytes.Contains(routes, []byte("// bogie:middleware")) || !bytes.Contains(routes, []byte(strings.TrimPrefix(middlewareSlot, "\n"))) {
		t.Error("routes.go.tmpl missing the middleware slot text")
	}
}
