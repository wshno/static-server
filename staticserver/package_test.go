package staticserver_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/wshno/static-server/staticserver"
)

func site(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("index"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A program that builds its Config in code and mounts the files next to a handler of its own.
func TestUseAsPackage(t *testing.T) {
	cfg := staticserver.DefaultConfig()
	cfg.Root = site(t)
	cfg.Rules = []staticserver.Rule{{Match: "^/$", CacheControl: "max-age=60"}}
	files, err := staticserver.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()

	mux := http.NewServeMux()
	mux.Handle("/", files)
	mux.HandleFunc("POST /own", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "index" || rec.Header().Get("Cache-Control") != "max-age=60" {
		t.Errorf("GET /: %d %q %v", rec.Code, rec.Body, rec.Header())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/own", nil))
	if rec.Code != http.StatusAccepted {
		t.Errorf("POST /own: %d", rec.Code)
	}
}

func TestNewChecksTheConfig(t *testing.T) {
	cfg := staticserver.DefaultConfig()
	cfg.Root = site(t)
	cfg.Rules = []staticserver.Rule{{Match: "("}}
	if _, err := staticserver.New(cfg); err == nil {
		t.Error("a rule that does not compile should be an error")
	}
}

func TestNewLeavesTheConfigAlone(t *testing.T) {
	dir := site(t)
	cfg := staticserver.DefaultConfig()
	cfg.Root = dir
	cfg.Mounts = []staticserver.Mount{{Prefix: "/a/", Dir: dir}, {Prefix: "/a/longer/", Dir: dir}}
	files, err := staticserver.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	if cfg.Mounts[0].Prefix != "/a/" {
		t.Errorf("New reordered the mounts of the caller: %v", cfg.Mounts)
	}
}

func TestHealthcheck(t *testing.T) {
	status := http.StatusNotFound
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	addr := srv.Listener.Addr().String()
	if err := staticserver.Healthcheck(addr); err != nil {
		t.Errorf("a 404 is an answer: %v", err)
	}
	status = http.StatusBadGateway
	if staticserver.Healthcheck(addr) == nil {
		t.Error("a 5xx should fail")
	}
	srv.Close()
	if staticserver.Healthcheck(addr) == nil {
		t.Error("no answer should fail")
	}
}
