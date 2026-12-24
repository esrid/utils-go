package views

import (
	"io"
	"maps"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

type node struct {
	Name     string
	Children []node
}

func renderComponents(extra fstest.MapFS, page string, data any) (string, error) {
	fsys := files(
		"components/Card.html", `<b>{{.title}}</b>{{if .badge}}<i>{{.badge}}</i>{{end}}<slot/><u>{{.title}}</u>`,
		"components/ui/Box.html", `<Card title={{.t}}><slot/></Card>`,
		"components/Icon.html", `<svg data-n="{{.name}}"></svg>`,
		"components/List.html", `{{range .items}}<li>{{.Name}}{{$.end}}</li>{{end}}`,
		"components/Tree.html", `<li>{{.n.Name}}{{range .n.Children}}<Tree n={{.}}/>{{end}}</li>`,
		"components/Any.html", `{{template "partials/p" .}}`,
		"partials/p.html", `<Icon name={{.x}}/>`,
		"pages/p.html", page,
	)
	maps.Copy(fsys, extra)
	v, err := New(Options{Templates: fsys})
	if err != nil {
		return "", err
	}
	var b strings.Builder
	err = v.Execute(&b, "p", data)
	return b.String(), err
}

func TestComponents(t *testing.T) {
	data := node{`<x> "&`, []node{{"a", nil}, {"b", []node{{"c", nil}}}}}
	const esc = `&lt;x&gt; &#34;&amp;`
	for _, tc := range [][2]string{
		{`<Card title="T">ok</Card>`, `<b>T</b>ok<u>T</u>`},
		{`<Card title='T'/>`, `<b>T</b><u>T</u>`},
		{`<Card title=""/>`, `<b></b><u></u>`},
		{`<Card title="1" badge/>`, `<b>1</b><i>true</i><u>1</u>`},
		{`<Card title={{.Name}} badge="N">{{.Name}}</Card>`, `<b>` + esc + `</b><i>N</i>` + esc + `<u>` + esc + `</u>`},
		{`{{range .Children}}<Card title="100% {{.Name}}!">{{.Name}}</Card>{{end}}`, `<b>100% a!</b>a<u>100% a!</u><b>100% b!</b>b<u>100% b!</u>`},
		{`<Card title="{{len .Children}}{{len .Name}}"/>`, `<b>26</b><u>26</u>`},
		{`{{$v := "z"}}<Card title={{$v}}><Box t="i">{{$v}}</Box></Card>`, `<b>z</b><b>i</b>z<u>i</u><u>z</u>`},
		{`<Card title="a &amp; b"/>`, `<b>a &amp; b</b><u>a &amp; b</u>`},
		{`<Card title={{"}}"}}/>`, `<b>}}</b><u>}}</u>`},
		{`<Card title="{{- printf "%s" "q" -}}"/>`, `<b>q</b><u>q</u>`},
		{`<Icon name="a b"/>`, `<svg data-n="a b"></svg>`},
		{`<List items={{.Children}} end="."/>`, `<li>a.</li><li>b.</li>`},
		{`<Tree n={{.}}/>`, `<li>` + esc + `<li>a</li><li>b<li>c</li></li></li>`},
		{`<style-guide><Icon name="a"/></style-guide><style>a{}</style>`, `<style-guide><svg data-n="a"></svg></style-guide><style>a{}</style>`},
		{`<Any x="1"/>`, `<svg data-n="1"></svg>`},
		{`{{if .Name}}<Card title="a">x</Card>{{else}}<Icon name="b"/>{{end}}`, `<b>a</b>x<u>a</u>`},
		{`{{/* it's <Nope> */}}{{- /* }} <Nope> */ -}}<DIV>x</DIV><script>"<Nope>"</script><slot/>`, `<DIV>x</DIV><script>"<Nope>"</script><slot/>`},
		{`{{define "z"}}<Card title={{.}}>k</Card>{{end}}{{template "z" "d"}}`, `<b>d</b>k<u>d</u>`},
	} {
		got, err := renderComponents(nil, tc[0], data)
		if err != nil || got != tc[1] {
			t.Errorf("%s\n got  %s\n want %s\n err  %v", tc[0], got, tc[1], err)
		}
	}
}

func TestComponentsKeepURLsSafe(t *testing.T) {
	link := files("components/Link.html", `<a href="{{.to}}"><slot/></a>`)
	got, err := renderComponents(link, `<Link to={{.}}>x</Link>`, "javascript:alert(1)")
	if err != nil || got != `<a href="#ZgotmplZ">x</a>` {
		t.Errorf("got %s, %v", got, err)
	}
}

func TestComponentErrors(t *testing.T) {
	for src, want := range map[string]string{
		"\n<Card titel=\"x\">a</Card>":       `pages/p:2: <Card> has no attribute "titel" (it has: badge, title)`,
		`<Card>a</Card>`:                     `<Card> needs attribute "title"`,
		`<Card title="x" title="y"/>`:        "repeated",
		`<Card title="x">a`:                  "<Card> is never closed",
		`<Crad title="x">a</Crad>`:           "no component <Crad>",
		`<Card title="x"><Box t="i"></Card>`: "but <Box> is open",
		`<Card title="{{if .}}a{{end}}"/>`:   `cannot contain {{if}}`,
		`{{range .}}<Card title="a">{{if .}}{{continue}}{{end}}</Card>{{end}}`: "{{continue}} would leave <Card> open",
		`{{range .}}<Card title="a">{{break}}</Card>{{end}}`:                   "{{break}} would leave <Card> open",
		`<Icon aria-label="x" name="a"/>`:                                      `cannot contain "-"`,
		"<Icon name={{printf\n\"a\"}}/>\n{{nope}}":                             "pages/p:3",
		`</Card>`:                 "closes nothing",
		`<Card title=x/>`:         "malformed <Card>",
		`<Icon name="x">a</Icon>`: "has no <slot/>",
		`{{if .}}<Card title="a">{{end}}x</Card>`:         "must be closed before {{end}}",
		`{{if .}}<Card title="a">x{{else}}</Card>{{end}}`: "must be closed before {{else}}",
		`<Card title="a">{{if .}}</Card>{{end}}`:          "inside {{if}}",
		"<Card title=\"x\"\n>\n</Card\n>\n{{nope}}":       "pages/p:5",
	} {
		_, err := renderComponents(nil, src, nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s\n got  %v\n want %s", src, err, want)
		}
	}
	for src, want := range map[string]string{
		`<slot/><slot/>`:           "only one <slot/>",
		`{{if .a}}<slot/>{{end}}`:  "cannot be inside {{if}}",
		`{{$x := 1}}<slot/>{{$x}}`: "undefined variable",
		"\n<slot/>\n\n{{.a.}}":     "components/Bad:4",
		`<Card/>`:                  `components/Bad:1: <Card> needs attribute "title"`,
	} {
		_, err := renderComponents(files("components/Bad.html", src), "x", nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("component %s\n got  %v\n want %s", src, err, want)
		}
	}
	if _, err := renderComponents(files("components/x/Card.html", ""), "x", nil); err == nil {
		t.Error("two components with the same name accepted")
	}
}

func TestComponentRegressions(t *testing.T) {
	name, calls := "ptr", 0
	data := struct {
		Ptr  *string
		Nil  any
		Kids []string
	}{&name, nil, []string{"a", "b"}}
	for _, tc := range []struct{ page, component, want string }{
		{`{<Icon name="a"/>}`, "", `{<svg data-n="a"></svg>}`},
		{`<Icon name="hi {{.Ptr}}{{.Nil}}{{len .Kids}}"/>`, "", `<svg data-n="hi ptr2"></svg>`},
		{`<Icon name="/a?x=1&copy=2&amp;y"/>`, "", `<svg data-n="/a?x=1&amp;copy=2&amp;y"></svg>`},
		{`<Card title={{next}}>x</Card>`, "", `<b>1</b>x<u>1</u>`},
		{`{{$x := "a"}}<Card title={{$x}}>{{$x = "b"}}</Card>`, "", `<b>a</b><u>a</u>`},
		{`<Card title="t">{{range .Kids}}{{.}}{{continue}}{{end}}</Card>`, "", `<b>t</b>ab<u>t</u>`},
		{"<Icon name={{-\n.Ptr\n-}}/>", "", `<svg data-n="ptr"></svg>`},
		{"{{-\n/* it's <Nope> */\n-}}ok", "", `ok`},
		{`<X/>`, `{{or .size "md"}}{{if and (not .a) (ne .b "c")}}y{{end}}`, `mdy`},
		{`<X prénom="z"/>`, `{{.prénom}}`, `z`},
		{`<X t="q">k</X>`, `<Card title={{.t}}><Card title="in"><slot/></Card></Card>`, `<b>q</b><b>in</b>k<u>in</u><u>q</u>`},
	} {
		calls = 0
		fsys := files(
			"components/Card.html", `<b>{{.title}}</b><slot/><u>{{.title}}</u>`,
			"components/Card/end.html", `clash`,
			"components/Icon.html", `<svg data-n="{{.name}}"></svg>`,
			"components/X.html", tc.component,
			"pages/p.html", tc.page)
		v, err := New(Options{Templates: fsys, Funcs: map[string]any{"next": func() int { calls++; return calls }}})
		if err != nil {
			t.Errorf("%s: %v", tc.page, err)
			continue
		}
		calls = 0
		var b strings.Builder
		if err := v.Execute(&b, "p", data); err != nil || b.String() != tc.want {
			t.Errorf("%s\n got  %s\n want %s\n err  %v", tc.page, b.String(), tc.want, err)
		}
	}
	for _, name := range []string{"Nav-Bar", "Nav_Bar", "Étape"} {
		got, err := renderComponents(files("components/"+name+".html", "e"), "<"+name+"/>", nil)
		if err != nil || got != "e" {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	// An attribute that would fail on nil is required.
	for _, src := range []string{`{{if .u.Name}}a{{end}}`, `{{if gt (len .u) 0}}a{{end}}`, `{{if .u | len}}a{{end}}`} {
		_, err := renderComponents(files("components/X.html", src), `<X/>`, nil)
		if err == nil || !strings.Contains(err.Error(), `needs attribute "u"`) {
			t.Errorf("%s: %v", src, err)
		}
	}
}

// Sites that do not use components must keep working unchanged.
func TestNoComponents(t *testing.T) {
	v := mustNew(t, Options{Templates: files(
		"components/card.html", `<b>{{.}}</b>`,
		"pages/a.html", `<Foo>{{template "components/card" .}}</Foo>`)})
	var b strings.Builder
	if err := v.Execute(&b, "a", "x"); err != nil || b.String() != `<Foo><b>x</b></Foo>` {
		t.Errorf("got %s, %v", b.String(), err)
	}
}

// hugeLoop matches {{range 1000000000}}, which would only stall the fuzzer.
var hugeLoop = regexp.MustCompile(`range[^}]*[0-9\'][^}]*\}`)

// Whatever the source, New must not panic, and values must stay escaped.
func FuzzComponents(f *testing.F) {
	for _, s := range []string{`<Card title={{.}} badge="a{{.}}">x</Card>`, `{{if .}}<Icon name='b'/>{{else}}<Box t="i">{{.}}</Box>{{end}}`, `{{/* ' */}}<!-- <Card> -->`, `{{range $i, $x := .}}<Card title="t">{{continue}}</Card>{{end}}`, `{<Card title='&copy;'>{{.}}</Card>}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		if strings.Contains(src, "evil") || hugeLoop.MatchString(src) {
			return
		}
		got, err := renderComponents(nil, src, "<evil>")
		if err == nil && !strings.Contains(src, "b") && !strings.Contains(src, "u") &&
			strings.Count(got, "<b>") != strings.Count(got, "<u>") {
			t.Errorf("%q rendered unbalanced: %s", src, got)
		}
		if err == nil && strings.Contains(got, "<evil>") {
			t.Errorf("%q rendered unescaped: %s", src, got)
		}
	})
}

func TestAttributesSurviveTheSlot(t *testing.T) {
	calls := 0
	v := mustNew(t, Options{
		Templates: files(
			"components/Card.html", `<b>{{.title}}</b><slot/><u>{{.title}}</u>`,
			// After the slot, the component must see only its own attributes.
			"components/X.html", `<Card title={{next}}><Card title="{{.t}}{{next}}"><slot/></Card></Card>{{range $k, $v := .}}{{$k}}={{$v}};{{end}}`,
			"components/Y.html", "<X t={{.t}}>\n<slot/>\n</X>",
			"pages/p.html", `{{range .}}<Y t={{.}}><X t="in">k</X></Y>{{end}}`),
		Funcs: map[string]any{"next": func() int { calls++; return calls }},
	})
	calls = 0
	var b strings.Builder
	if err := v.Execute(&b, "p", []string{"a", "c"}); err != nil {
		t.Fatal(err)
	}
	const want = "<b>1</b><b>a2</b>\n<b>3</b><b>in4</b>k<u>in4</u><u>3</u>t=in;\n<u>a2</u><u>1</u>t=a;" +
		"<b>5</b><b>c6</b>\n<b>7</b><b>in8</b>k<u>in8</u><u>7</u>t=in;\n<u>c6</u><u>5</u>t=c;"
	if b.String() != want {
		t.Errorf("got  %s\nwant %s", b.String(), want)
	}
}

// Calling a component as a partial must not write to the caller's map.
func TestSaveLeavesCallerDataAlone(t *testing.T) {
	v := mustNew(t, Options{Templates: files(
		"components/Card.html", `<b>{{.t}}</b><slot/>`,
		"components/X.html", `<Card t={{.t}}><slot/></Card>`,
		"pages/p.html", `{{template "components/X" .}}`)})
	data := map[string]any{"t": "a"}
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if err := v.Execute(io.Discard, "p", data); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if len(data) != 1 {
		t.Errorf("caller's map changed: %v", data)
	}
}

func TestUnusedComponentsAreChecked(t *testing.T) {
	for src, want := range map[string]string{
		`{{.a}}{{template "partials/nope" .}}`:       "partials/nope",
		`<slot/>{{if .a}}{{template "nope"}}{{end}}`: "nope",
		`<a href="{{.a}}`:                            "components/Bad",
		`{{if .a}}<a href="{{end}}`:                  "components/Bad",
	} {
		_, err := renderComponents(files("components/Bad.html", src), "x", nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s\n got  %v\n want %s", src, err, want)
		}
	}
	for _, src := range []string{
		`<a href="{{.to}}"><slot/></a>`, `<p title="<slot/>">`, `<script>let x = {{.d}}</script>`,
		`{{len .items}}`, `<Bad/>`, `<td>{{.x}}</td>`,
	} {
		if _, err := renderComponents(files("components/Bad.html", src), "x", nil); err != nil {
			t.Errorf("%s: %v", src, err)
		}
	}
	// The check must not run the component.
	v, err := New(Options{
		Templates: files("components/Bad.html", `{{boom}}<slot/>{{boom}}`, "pages/p.html", "x"),
		Funcs:     map[string]any{"boom": func() string { t.Error("component was run"); return "" }},
	})
	if v == nil || err != nil {
		t.Error(err)
	}
	// Components that only make sense together.
	got, err := renderComponents(files("components/Open.html", `<a href="`, "components/Close.html", `">`), `<Open/>/x<Close/>y</a>`, nil)
	if err != nil || got != `<a href="/x">y</a>` {
		t.Errorf("got %s, %v", got, err)
	}
}
