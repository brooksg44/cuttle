package project_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/brooksg44/cuttle/project"
	"github.com/brooksg44/cuttle/server"
)

func TestHMI(t *testing.T) {
	manifest := structFiles["cuttle.yaml"] + "server: { hmi: ./screens }\n"
	files := map[string]string{
		"cuttle.yaml":        manifest,
		"screens/index.html": "<h1>pumps</h1>", "screens/sub/a.js": "1", "screens/.secret": "no",
	}
	p := load(t, with(files))
	for _, d := range p.Diags {
		t.Error(d)
	}
	e, err := p.Engine("", nil)
	if err != nil {
		t.Fatal(err)
	}
	h := server.New(server.Options{Project: p, Engine: e})
	get := func(url string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		return w
	}
	for url, want := range map[string]string{
		"/hmi/": "<h1>pumps</h1>", "/hmi/sub/a.js": "1", "/hmi.js": "CuttleHMI", "/hmi.css": "--surface",
		"/": "Application network", "/api/network": `"hmi":true`,
	} {
		if w := get(url); w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %.80s", url, w.Code, w.Body)
		}
	}
	if ct := get("/hmi/").Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Error("content type", ct)
	}
	// Nothing outside the folder, and no listings.
	for _, url := range []string{"/hmi/.secret", "/hmi/sub/", "/hmi/sub", "/hmi/none.js", "/hmi/%2e%2e/cuttle.yaml", "/hmi/..%2fcuttle.yaml"} {
		if w := get(url); w.Code == 200 {
			t.Errorf("%s was served: %.80s", url, w.Body)
		}
	}
	for _, c := range [][2]string{{"./screens", "none"}, {"./screens", "../x"}, {"./screens", "."}, {"./screens", "io"}} {
		p := load(t, with(map[string]string{"cuttle.yaml": strings.Replace(manifest, c[0], c[1], 1)}))
		if len(p.Diags) != 1 || !strings.Contains(p.Diags[0].Error(), "server.hmi") {
			t.Errorf("%s: %v", c[1], p.Diags)
		}
	}
}

func TestUnknownSetting(t *testing.T) {
	_, err := project.Load(fstest.MapFS{"cuttle.yaml": {Data: []byte("name: t\nserver:\n  later: 1\n")}})
	if err == nil || !strings.Contains(err.Error(), "line 3: unknown setting later; a newer cuttle may be needed") || strings.Contains(err.Error(), "struct") {
		t.Error(err)
	}
}
