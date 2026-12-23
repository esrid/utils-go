package views

import (
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

func files(pairs ...string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for i := 0; i < len(pairs); i += 2 {
		fsys[pairs[i]] = &fstest.MapFile{Data: []byte(pairs[i+1])}
	}
	return fsys
}

func site() Options {
	return Options{
		Templates: files(
			"layout.html", `<title>{{block "title" .}}Site{{end}}</title><link href="{{asset "css/a b.css"}}">{{block "main" .}}{{end}}`,
			"partials/card.html", `<b>{{.Title}}{{.N}}</b>`,
			"pages/home.html", `{{template "layout" .}}{{define "main"}}<p>{{.Name}}</p>{{block "row" .}}<i>{{.Name}}</i>{{end}}{{end}}`,
			"pages/posts/home.html", `{{template "layout" .}}{{define "title"}}Posts{{end}}{{define "main"}}{{template "partials/card" dict "Title" .Name "N" 2}}{{end}}`,
			"pages/mail.html", `Hi {{shout .Name}}`,
		),
		Static: files("css/a b.css", "body{}"),
		Funcs:  template.FuncMap{"shout": strings.ToUpper},
	}
}

func mustNew(t *testing.T, o Options) *Views {
	t.Helper()
	v, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

type person struct{ Name string }

func TestRender(t *testing.T) {
	v := mustNew(t, site())
	w := httptest.NewRecorder()
	if err := v.Render(w, http.StatusTeapot, "home", person{"<x>"}); err != nil {
		t.Fatal(err)
	}
	body := w.Body.String()
	for _, want := range []string{"<title>Site</title>", "<p>&lt;x&gt;</p><i>&lt;x&gt;</i>", `href="/static/css/a%20b.css?v=`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in %s", want, body)
		}
	}
	if w.Code != http.StatusTeapot || w.Header().Get("Content-Type") != "text/html; charset=utf-8" || w.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("status %d, headers %v", w.Code, w.Header())
	}

	// Same base name and same blocks as home, but its own set.
	w = httptest.NewRecorder()
	w.Header().Set("Cache-Control", "private, no-cache")
	if err := v.Render(w, 200, "posts/home", person{"n"}); err != nil {
		t.Fatal(err)
	}
	if body := w.Body.String(); !strings.Contains(body, "<title>Posts</title>") || !strings.Contains(body, "<b>n2</b>") {
		t.Errorf("posts/home: %s", body)
	}
	if got := w.Header().Get("Cache-Control"); got != "private, no-cache" {
		t.Errorf("Cache-Control overwritten: %q", got)
	}
}

func TestRenderBlockAndExecute(t *testing.T) {
	v := mustNew(t, site())
	for range 2 { // before and after the full page is used
		w := httptest.NewRecorder()
		if err := v.RenderBlock(w, 200, "home", "row", person{"<x>"}); err != nil {
			t.Fatal(err)
		}
		if got := w.Body.String(); got != "<i>&lt;x&gt;</i>" {
			t.Errorf("block = %q", got)
		}
		if err := v.Execute(io.Discard, "home", person{"a"}); err != nil {
			t.Fatal(err)
		}
	}
	var b strings.Builder
	if err := v.Execute(&b, "mail", person{"al"}); err != nil || b.String() != "Hi AL" {
		t.Errorf("mail = %q, %v", b.String(), err)
	}
}

func TestErrorsWriteNothing(t *testing.T) {
	v := mustNew(t, site())
	for name, render := range map[string]func(w http.ResponseWriter) error{
		"unknown page":  func(w http.ResponseWriter) error { return v.Render(w, 200, "nope", nil) },
		"unknown block": func(w http.ResponseWriter) error { return v.RenderBlock(w, 200, "home", "nope", nil) },
		"empty block":   func(w http.ResponseWriter) error { return v.RenderBlock(w, 200, "home", "", person{}) },
		"wrong field":   func(w http.ResponseWriter) error { return v.Render(w, 200, "home", struct{ X int }{}) },
		"missing key":   func(w http.ResponseWriter) error { return v.Render(w, 200, "home", map[string]any{}) },
	} {
		w := httptest.NewRecorder()
		if err := render(w); err == nil {
			t.Errorf("%s: want an error", name)
		}
		if w.Body.Len() != 0 || len(w.Header()) != 0 {
			t.Errorf("%s: wrote %q %v", name, w.Body, w.Header())
		}
	}
	w := httptest.NewRecorder()
	if err := v.RenderError(w, 404, "nope", nil); err == nil {
		t.Error("RenderError hid the error")
	}
	if w.Code != 404 || w.Body.String() != "Not Found\n" {
		t.Errorf("fallback = %d %q", w.Code, w.Body)
	}
}

func TestNewReportsBrokenTemplates(t *testing.T) {
	for name, fsys := range map[string]fstest.MapFS{
		"syntax":          files("pages/a.html", `{{if}}`),
		"unknown func":    files("pages/a.html", `{{nope}}`),
		"missing partial": files("pages/a.html", `{{.X}}{{template "partials/nope" .}}`),
		"broken html":     files("pages/a.html", `<a href="{{.X}}`),
		"no pages":        files("layout.html", `x`),
	} {
		if _, err := New(Options{Templates: fsys}); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	_, err := New(Options{Templates: files("pages/a.html", `{{template "x"}}`, "pages/b.html", `{{template "y"}}`)})
	if err == nil || !strings.Contains(err.Error(), "pages/a") || !strings.Contains(err.Error(), "pages/b") {
		t.Errorf("want both pages reported, got %v", err)
	}
	if _, err := New(Options{}); err == nil {
		t.Error("nil Templates accepted")
	}
	if _, err := New(Options{Templates: files("pages/a.html", ""), StaticPrefix: "static"}); err == nil {
		t.Error("bad StaticPrefix accepted")
	}
}

func TestDict(t *testing.T) {
	if _, err := dict("a"); err == nil {
		t.Error("odd arguments accepted")
	}
	if _, err := dict(1, 2); err == nil {
		t.Error("non-string key accepted")
	}
}

func TestStatic(t *testing.T) {
	v := mustNew(t, site())
	link, err := v.asset("css/a b.css")
	if err != nil {
		t.Fatal(err)
	}
	const forever = "public, max-age=31536000, immutable"
	get := func(path string, header ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if len(header) == 2 {
			r.Header.Set(header[0], header[1])
		}
		w := httptest.NewRecorder()
		v.Static().ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct {
		path  string
		code  int
		cache string
	}{
		{link, 200, forever},
		{"/static/css/a%20b.css", 200, "no-cache"},
		{"/static/css/a%20b.css?v=old", 200, "no-cache"},
		{"/static/css/a%20b.css?v=", 200, "no-cache"},
		{"/static/css/", 404, ""},
		{"/static/css", 404, ""},
		{"/static/", 404, ""},
		{"/static/nope.css?v=1", 404, ""},
		{"/static/../views.go", 404, ""},
		{"/other", 404, ""},
	} {
		w := get(tc.path)
		if w.Code != tc.code || w.Header().Get("Cache-Control") != tc.cache {
			t.Errorf("%s = %d %q, want %d %q", tc.path, w.Code, w.Header().Get("Cache-Control"), tc.code, tc.cache)
		}
	}
	w := get(link)
	if w.Body.String() != "body{}" || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/css") {
		t.Errorf("got %q %v", w.Body, w.Header())
	}
	if w := get(link, "If-None-Match", w.Header().Get("ETag")); w.Code != http.StatusNotModified {
		t.Errorf("If-None-Match = %d, want 304", w.Code)
	}
	if _, err := v.asset("nope.css"); err == nil {
		t.Error("asset accepted an unknown file")
	}

	none := mustNew(t, Options{Templates: files("pages/a.html", ""), Reload: true})
	w = httptest.NewRecorder()
	none.Static().ServeHTTP(w, httptest.NewRequest("GET", "/static/x", nil))
	if w.Code != 404 {
		t.Errorf("without Static = %d, want 404", w.Code)
	}
}

func TestReload(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("templates/pages/a.html", `one <img src="{{asset "x.css"}}">`)
	write("static/x.css", "1")
	v := mustNew(t, Options{Templates: os.DirFS(dir + "/templates"), Static: os.DirFS(dir + "/static"), Reload: true})
	render := func() string {
		var b strings.Builder
		if err := v.Execute(&b, "a", nil); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	first := render()
	write("static/x.css", "2")
	second := render()
	if first == second {
		t.Error("asset hash did not change with the file")
	}
	write("templates/pages/a.html", "two")
	if got := render(); got != "two" {
		t.Errorf("after edit = %q", got)
	}
	w := httptest.NewRecorder()
	v.Static().ServeHTTP(w, httptest.NewRequest("GET", "/static/", nil))
	if w.Code != 404 {
		t.Errorf("directory = %d, want 404", w.Code)
	}
}

func TestConcurrentRendersKeepTheirData(t *testing.T) {
	v := mustNew(t, site())
	var wg sync.WaitGroup
	for i := range 200 {
		wg.Go(func() {
			name := fmt.Sprintf("user%d", i)
			var full, block strings.Builder
			if err := v.Execute(&full, "home", person{name}); err != nil {
				t.Error(err)
			}
			w := httptest.NewRecorder()
			if err := v.RenderBlock(w, 200, "home", "row", person{name}); err != nil {
				t.Error(err)
			}
			block.WriteString(w.Body.String())
			if !strings.Contains(full.String(), "<p>"+name+"</p>") || block.String() != "<i>"+name+"</i>" {
				t.Errorf("%s got %q and %q", name, full.String(), block.String())
			}
		})
	}
	wg.Wait()
}
