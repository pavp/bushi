package engram

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func latestRepo(t *testing.T, tag string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/Gentleman-Programming/engram/releases/tag/"+tag, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func newerDeps(t *testing.T, link, version, tag string) Deps {
	w := &brewWorld{version: version}
	return Deps{Run: w.run, LookPath: func(string) (string, error) { return link, nil }, HTTP: http.DefaultClient, Repo: latestRepo(t, tag)}
}

func TestNewerReportsALaterEngramRelease(t *testing.T) {
	link, _ := brewEngram(t)
	from, to, ok := Newer(context.Background(), newerDeps(t, link, "3.8.0", "v3.9.0"))
	if !ok || from != "3.8.0" || to != "3.9.0" {
		t.Errorf("Newer = %q, %q, %v", from, to, ok)
	}
}

func TestNewerIsQuietWhenEngramIsLatest(t *testing.T) {
	link, _ := brewEngram(t)
	if _, _, ok := Newer(context.Background(), newerDeps(t, link, "3.9.0", "v3.9.0")); ok {
		t.Error("Newer reports an update for the latest engram")
	}
}

func TestNewerIsQuietWithoutEngramOrOffline(t *testing.T) {
	d := newerDeps(t, "", "3.8.0", "v3.9.0")
	d.LookPath = func(string) (string, error) { return "", errors.New("not found") }
	if _, _, ok := Newer(context.Background(), d); ok {
		t.Error("Newer reports an update without engram")
	}
	link, _ := brewEngram(t)
	d = newerDeps(t, link, "3.8.0", "v3.9.0")
	d.Repo = "http://127.0.0.1:1"
	if _, _, ok := Newer(context.Background(), d); ok {
		t.Error("Newer reports an update offline")
	}
}
