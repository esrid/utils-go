package views

import (
	"maps"
	"strings"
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
		"\n<Card titel=\"x\">a</Card>":                    `pages/p:2: <Card> has no attribute "titel" (it has: badge, title)`,
		`<Card>a</Card>`:                                  `<Card> needs attribute "title"`,
		`<Card title="x" title="y"/>`:                     "repeated",
		`<Card title="x">a`:                               "<Card> is never closed",
		`<Crad title="x">a</Crad>`:                        "no component <Crad>",
		`<Card title="x"><Box t="i"></Card>`:              "but <Box> is open",
		`<Card title="{{if .}}a{{end}}"/>`:                `cannot contain {{if}}`,
		`</Card>`:                                         "closes nothing",
		`<Card title=x/>`:                                 "malformed <Card>",
		`<Icon name="x">a</Icon>`:                         "has no <slot/>",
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

// Whatever the source, New must not panic, and values must stay escaped.
func FuzzComponents(f *testing.F) {
	for _, s := range []string{`<Card title={{.}} badge="a{{.}}">x</Card>`, `{{if .}}<Icon name='b'/>{{else}}<Box t="i">{{.}}</Box>{{end}}`, `{{/* ' */}}<!-- <Card> -->`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		if strings.Contains(src, "evil") {
			return
		}
		got, err := renderComponents(nil, src, "<evil>")
		if err == nil && strings.Contains(got, "<evil>") {
			t.Errorf("%q rendered unescaped: %s", src, got)
		}
	})
}
