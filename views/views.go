// Package views renders html/template pages and serves the static files they
// use. It adds structure around the standard library, not a new template
// language.
//
// Templates are the .html files of one file system, named by path without the
// extension. Files under pages/ are pages. All others (layouts, partials) are
// shared by every page:
//
//	layout.html            {{template "layout" .}}
//	partials/card.html     {{template "partials/card" .}}
//	pages/home.html        Render(w, 200, "home", data)
//	pages/posts/list.html  Render(w, 200, "posts/list", data)
//
// A page picks its layout by calling it, then fills in the layout's blocks:
//
//	{{template "layout" .}}
//	{{define "main"}}<h1>{{.Title}}</h1>{{end}}
//
// Each page has its own template set, so two pages can define the same block.
//
// A capitalized file under components/ is also a tag, usable in every
// template. <slot/> marks where the content goes:
//
//	components/Card.html   <article><h2>{{.title}}</h2><slot/></article>
//	pages/home.html        <Card title={{.Name}}><p>Hello</p></Card>
//
// New reports unknown components, missing or unknown attributes, and tags that
// do not nest. An attribute is optional if the component tests it with
// {{if .x}} or {{with .x}}, or gives a default with {{or .x "md"}}.
package views

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"path"
	"slices"
	"strings"
)

// Options configures New. Only Templates is required.
type Options struct {
	// Templates holds the .html files. With embed.FS, use fs.Sub to make the
	// templates directory the root.
	Templates fs.FS
	// Static holds the files behind the asset function and Static handler.
	// Everything in it is public.
	Static fs.FS
	// StaticPrefix is the URL path of Static; it defaults to "/static/".
	StaticPrefix string
	// Funcs adds template functions, and may replace asset and dict. They must
	// be safe for concurrent use and must not depend on the current request:
	// pass request values, such as a CSP nonce, in the page data.
	Funcs template.FuncMap
	// Reload reads files again on every use. Set it in development only, with
	// os.DirFS. Without it, files must not change while the program runs.
	Reload bool
}

// Views is safe for concurrent use.
type Views struct {
	options Options
	pages   map[string]*template.Template
	hashes  map[string]string // static file name to content hash
}

// New parses every page. It reports syntax errors, calls to missing templates
// and HTML that cannot be escaped safely. A mistyped field only shows when a
// page runs with real data, so render each page once in your tests.
//
// To find these errors New executes each page with nil data, which can call
// your Funcs.
func New(options Options) (*Views, error) {
	if options.Templates == nil {
		return nil, errors.New("views: Options.Templates is required")
	}
	if options.StaticPrefix == "" {
		options.StaticPrefix = "/static/"
	}
	if !strings.HasPrefix(options.StaticPrefix, "/") || !strings.HasSuffix(options.StaticPrefix, "/") {
		return nil, fmt.Errorf("views: StaticPrefix %q must start and end with /", options.StaticPrefix)
	}
	v := &Views{options: options}
	var err error
	if v.hashes, err = hashFiles(options.Static); err != nil {
		return nil, fmt.Errorf("views: static files: %w", err)
	}
	if v.pages, err = v.load(); err != nil {
		return nil, fmt.Errorf("views: %w", err)
	}
	return v, nil
}

// Render sends a page. It renders to memory first: on error it returns without
// touching w, so the caller can still send an error page.
//
// Content-Type and Cache-Control default to HTML and "no-cache". Set
// Cache-Control to "private, no-cache" before Render for pages that depend on
// who is signed in.
func (v *Views) Render(w http.ResponseWriter, status int, page string, data any) error {
	return v.render(w, status, page, "", data)
}

// RenderBlock sends one {{block}} or {{define}} of a page, for example to
// replace part of a page with htmx. Never take block from the request.
func (v *Views) RenderBlock(w http.ResponseWriter, status int, page, block string, data any) error {
	if block == "" {
		return errors.New("views: empty block name")
	}
	return v.render(w, status, page, block, data)
}

// RenderError sends an error page. Unlike Render it always responds: if the
// page itself fails, it sends the status as plain text. The returned error is
// for logging only.
func (v *Views) RenderError(w http.ResponseWriter, status int, page string, data any) error {
	err := v.Render(w, status, page, data)
	if err != nil {
		http.Error(w, http.StatusText(status), status)
	}
	return err
}

// Execute writes a page to w, for example for an email. It writes nothing if
// the page fails.
func (v *Views) Execute(w io.Writer, page string, data any) error {
	buf, err := v.execute(page, "", data)
	if err != nil {
		return err
	}
	_, err = buf.WriteTo(w)
	return err
}

func (v *Views) render(w http.ResponseWriter, status int, page, block string, data any) error {
	buf, err := v.execute(page, block, data)
	if err != nil {
		return err
	}
	h := w.Header()
	if h.Get("Content-Type") == "" {
		h.Set("Content-Type", "text/html; charset=utf-8")
	}
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "no-cache")
	}
	w.WriteHeader(status)
	// The status is sent, so a failure here means that the client went away.
	_, _ = buf.WriteTo(w)
	return nil
}

func (v *Views) execute(page, block string, data any) (*bytes.Buffer, error) {
	pages := v.pages
	if v.options.Reload {
		var err error
		if pages, err = v.load(); err != nil {
			return nil, fmt.Errorf("views: %w", err)
		}
	}
	t, ok := pages[page]
	if !ok {
		return nil, fmt.Errorf("views: no page %q", page)
	}
	if block == "" {
		block = t.Name()
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, block, data); err != nil {
		return nil, fmt.Errorf("views: page %q: %w", page, err)
	}
	return &buf, nil
}

func (v *Views) load() (map[string]*template.Template, error) {
	funcs := template.FuncMap{"asset": v.asset, "dict": dict}
	maps.Copy(funcs, v.options.Funcs)
	maps.Copy(funcs, template.FuncMap{propsFunc: newAttributes, textFunc: text, saveFunc: save, loadFunc: load})
	shared := template.New("").Funcs(funcs).Option("missingkey=error")

	sources := map[string]string{} // template name to source
	err := fs.WalkDir(v.options.Templates, ".", func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, ok := strings.CutSuffix(file, ".html")
		if !ok || d.IsDir() {
			return nil
		}
		src, err := fs.ReadFile(v.options.Templates, file)
		if err != nil {
			return err
		}
		sources[name] = string(src)
		return nil
	})
	if err != nil {
		return nil, err
	}

	names := slices.Sorted(maps.Keys(sources))
	components, err := findComponents(names)
	if err != nil {
		return nil, err
	}
	if err := parseComponents(shared, sources, components); err != nil {
		return nil, err
	}
	pageSources := map[string]string{} // page name to source
	var errs []error
	for _, name := range names {
		page, isPage := strings.CutPrefix(name, "pages/")
		if c := components[path.Base(name)]; c != nil && c.file == name {
			continue
		}
		src := sources[name]
		if len(components) > 0 { // otherwise templates are used as they are
			if src, _, _, err = rewrite(name, src, components, false); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		if isPage {
			pageSources[page] = src
		} else if _, err := shared.New(name).Parse(src); err != nil {
			return nil, err
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	if len(components) > 0 {
		if err := checkComponents(shared, components); err != nil {
			return nil, err
		}
	}
	if len(pageSources) == 0 {
		return nil, errors.New("no .html files in pages/")
	}

	pages := make(map[string]*template.Template, len(pageSources))
	for page, src := range pageSources {
		t, err := parsePage(shared, "pages/"+page, src)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		pages[page] = t
	}
	return pages, errors.Join(errs...)
}

func parsePage(shared *template.Template, name, src string) (*template.Template, error) {
	set, err := shared.Clone()
	if err != nil {
		return nil, err
	}
	t, err := set.New(name).Parse(src)
	if err != nil {
		return nil, err
	}
	// html/template finds missing templates and unsafe HTML on first use.
	// Other errors only mean that the page needs data.
	err = t.Execute(io.Discard, nil)
	if _, ok := errors.AsType[*template.Error](err); ok {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return t, nil
}

// dict passes several values to a partial:
//
//	{{template "partials/card" dict "Title" .Name "Open" true}}
func dict(pairs ...any) (map[string]any, error) {
	if len(pairs)%2 != 0 {
		return nil, errors.New("dict: want pairs of key and value")
	}
	m := make(map[string]any, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		key, ok := pairs[i].(string)
		if !ok {
			return nil, fmt.Errorf("dict: key %v is not a string", pairs[i])
		}
		m[key] = pairs[i+1]
	}
	return m, nil
}
