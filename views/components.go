package views

import (
	"errors"
	"fmt"
	"html"
	"html/template"
	"io"
	"maps"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template/parse"
)

// This file turns <Card title={{.Name}}>...</Card> into standard template
// calls, in memory, before html/template parses the source. Escaping is still
// done by html/template.
//
// A component becomes two templates: "components/Card" for the part before
// <slot/> and "components/Card//end" for the part after it. No file can have
// the second name, because io/fs does not allow "//".

// component is a file such as components/Card.html.
type component struct {
	file  string // template name: components/Card
	slot  bool
	used  bool            // another template has its tag
	attrs map[string]bool // attribute name to required; nil until known
	open  bool            // the component uses its whole data, so any attribute is allowed
}

const (
	action = "\\{\\{(?:-\\s)?/\\*(?s:.*?)\\*/(?:\\s-)?\\}\\}" + // comment
		"|\\{\\{(?:\"(?:\\\\.|[^\"\\\\])*\"|'(?:\\\\.|[^'\\\\])*'|`[^`]*`|[^\"'`])*?\\}\\}"
	endSuffix = "//end"
	// These are separate from dict and print, which Options.Funcs may replace.
	propsFunc = "_props"
	textFunc  = "_text"
	saveFunc  = "_save"
	loadFunc  = "_load"
)

var (
	componentName = regexp.MustCompile(`^\p{Lu}[\p{L}\p{M}\p{Nd}_-]*$`)
	// Comments, scripts and styles match first, so tags in them are left alone.
	tokenPattern = regexp.MustCompile(`<!--(?s:.*?)-->|<(?i:script)[\s>](?s:.*?)</(?i:script)|<(?i:style)[\s>](?s:.*?)</(?i:style)` +
		`|(` + action + `)|(<slot\s*/>)|<(/?)(\p{Lu}[\p{L}\p{M}\p{Nd}_-]*)`)
	attrPattern = regexp.MustCompile(`^\s+([\p{L}_][\p{L}\p{Nd}_]*)(?:=(` + action +
		`|"(?:` + action + `|[^"])*"|'(?:` + action + `|[^'])*'))?`)
	tagEnd        = regexp.MustCompile(`^\s*(/?)>`)
	actionPattern = regexp.MustCompile(action)
	keyword       = regexp.MustCompile(`^\{\{(?:-\s)?\s*(if|range|with|block|define|else|end|break|continue)\b`)
	trimMarkers   = regexp.MustCompile(`^-\s|\s-$`)
	// Only entities with a semicolon: "&copy=1" in a URL is not a copyright sign.
	entity = regexp.MustCompile(`&(?:#[0-9]+|#[xX][0-9a-fA-F]+|[A-Za-z][A-Za-z0-9]*);`)
)

// findComponents returns the components among the template names, by tag name.
func findComponents(names []string) (map[string]*component, error) {
	found := map[string]*component{}
	for _, name := range names {
		tag := path.Base(name)
		if !strings.HasPrefix(name, "components/") || !componentName.MatchString(tag) {
			continue
		}
		if other := found[tag]; other != nil {
			return nil, fmt.Errorf("%s and %s define the same component <%s>", other.file, name, tag)
		}
		found[tag] = &component{file: name}
	}
	return found, nil
}

// parseComponents adds the components to shared.
func parseComponents(shared *template.Template, sources map[string]string, components map[string]*component) error {
	tags := slices.Sorted(maps.Keys(components))
	// Every slot and attribute must be known before calls can be checked.
	for _, tag := range tags {
		c := components[tag]
		head, tail, slot, err := rewrite(c.file, sources[c.file], components, true)
		if err != nil {
			return err
		}
		c.slot = slot
		a := attrFinder{used: map[string]bool{}, optional: map[string]bool{}}
		for _, src := range []string{head, tail} {
			tree := parse.New(c.file)
			tree.Mode = parse.SkipFuncCheck
			if _, err := tree.Parse(src, "", "", map[string]*parse.Tree{}); err != nil {
				if slot && strings.Contains(err.Error(), "undefined variable") {
					err = fmt.Errorf("%w (a variable cannot be used on both sides of <slot/>)", err)
				}
				return err
			}
			a.visit(tree.Root, true, false)
		}
		c.open = a.open
		c.attrs = map[string]bool{}
		for name := range a.used {
			c.attrs[name] = !a.optional[name]
		}
	}
	for _, tag := range tags {
		c := components[tag]
		head, tail, _, err := rewrite(c.file, sources[c.file], components, false)
		if err != nil {
			return err
		}
		if _, err := shared.New(c.file).Parse(head); err != nil {
			return err
		}
		if !c.slot {
			continue
		}
		if _, err := shared.New(c.file + endSuffix).Parse(tail); err != nil {
			return err
		}
	}
	return nil
}

// checkComponents finds missing templates and unsafe HTML in every component,
// including those that no page uses.
func checkComponents(shared *template.Template, components map[string]*component) error {
	set, err := shared.Clone()
	if err != nil {
		return err
	}
	tags := slices.Sorted(maps.Keys(components))
	const prefix = "check//"
	for _, tag := range tags { // html/template cannot parse after the first Execute
		c := components[tag]
		// html/template checks everything before it runs anything, and then
		// index fails, so that no component runs.
		src := fmt.Sprintf(`{{$_ := index nil 0}}{{template %q .}}`, c.file)
		if c.slot {
			src += fmt.Sprintf(`{{template %q .}}`, c.file+endSuffix)
		}
		if _, err := set.New(prefix + tag).Parse(src); err != nil {
			return err
		}
	}
	var errs []error
	for _, tag := range tags {
		c := components[tag]
		err, ok := errors.AsType[*template.Error](set.ExecuteTemplate(io.Discard, prefix+tag, nil))
		if !ok {
			continue // only the error of index
		}
		if err.ErrorCode == template.ErrEndContext && c.used {
			continue // it may be completed where it is used, which has its own check
		}
		errs = append(errs, fmt.Errorf("%s: %w", c.file, err))
	}
	return errors.Join(errs...)
}

// rewrite replaces component tags with template calls. In a component it also
// splits the source at <slot/>. A scan only finds the slot: it does not check
// how other components are called.
func rewrite(name, src string, components map[string]*component, scan bool) (head, tail string, slot bool, err error) {
	// An open tag or {{if}}. They share a stack, so that they must nest.
	type opened struct {
		tag  string
		vals string // variable that holds the attributes
		args string // expression that computes them
	}
	var stack []opened
	var out strings.Builder
	_, isComponent := components[path.Base(name)]
	isComponent = isComponent && components[path.Base(name)].file == name

	pos := 0
	for {
		m := tokenPattern.FindStringSubmatchIndex(src[pos:])
		if m == nil {
			break
		}
		start := pos + m[0]
		text := src[pos:start]
		token := src[start : pos+m[1]]
		group := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return src[pos+m[2*i] : pos+m[2*i+1]]
		}
		act, slotTag, slash, tag := group(1), group(2), group(3), group(4)
		pos += m[1]
		if before, ok := strings.CutSuffix(text, "{"); ok && components[tag] != nil {
			text = before + `{{"{"}}` // "{" followed by "{{template" is a syntax error
		}
		out.WriteString(text)
		fail := func(format string, args ...any) (string, string, bool, error) {
			line := 1 + strings.Count(src[:start], "\n")
			return "", "", false, fmt.Errorf("%s:%d: %s", name, line, fmt.Sprintf(format, args...))
		}

		if act != "" {
			out.WriteString(token)
			k := keyword.FindStringSubmatch(act)
			if k == nil {
				continue
			}
			if k[1] == "break" || k[1] == "continue" {
				for _, o := range slices.Backward(stack) {
					if o.tag == "{{range}}" {
						break
					}
					if !strings.HasPrefix(o.tag, "{{") {
						return fail("{{%s}} would leave <%s> open", k[1], o.tag)
					}
				}
				continue
			}
			if k[1] != "end" && k[1] != "else" {
				stack = append(stack, opened{tag: "{{" + k[1] + "}}"})
				continue
			}
			if len(stack) == 0 {
				continue // html/template reports it
			}
			if top := stack[len(stack)-1].tag; !strings.HasPrefix(top, "{{") {
				return fail("<%s> must be closed before {{%s}}", top, k[1])
			}
			if k[1] == "end" {
				stack = stack[:len(stack)-1]
			}
			continue
		}

		if slotTag != "" {
			if !isComponent {
				out.WriteString(token)
				continue
			}
			if slot {
				return fail("a component can have only one <slot/>")
			}
			// Variables do not exist after the slot, so the attributes of the
			// open tags go through this component's own data.
			load := ""
			for i, o := range stack {
				if strings.HasPrefix(o.tag, "{{") {
					return fail("<slot/> cannot be inside %s", o.tag)
				}
				if scan { // "$" would look like a use of the whole data
					stack[i].vals = o.args
					continue
				}
				fmt.Fprintf(&out, `{{$_ := %s $ %q %s}}`, saveFunc, o.vals, o.vals)
				load += fmt.Sprintf(`{{%s := %s $ %q}}`, o.vals, loadFunc, o.vals)
			}
			slot = true
			head = out.String()
			out.Reset()
			out.WriteString(newlines(src[:pos]) + load)
			continue
		}

		c := components[tag]
		if c == nil {
			if tag != "" && tag != strings.ToUpper(tag) {
				return fail("no component <%s>", tag)
			}
			out.WriteString(token) // comment, script, style, or HTML such as <DIV>
			continue
		}

		if slash != "" {
			end := tagEnd.FindStringSubmatch(src[pos:])
			if end == nil || end[1] != "" {
				return fail("malformed </%s>", tag)
			}
			if len(stack) == 0 {
				return fail("</%s> closes nothing", tag)
			}
			top := stack[len(stack)-1]
			if top.tag != tag {
				if strings.HasPrefix(top.tag, "{{") {
					return fail("</%s> inside %s, but opened outside", tag, top.tag)
				}
				return fail("</%s> found, but <%s> is open", tag, top.tag)
			}
			stack = stack[:len(stack)-1]
			fmt.Fprintf(&out, `{{template %q %s}}`, c.file+endSuffix, top.vals)
			out.WriteString(newlines(end[0]))
			pos += len(end[0])
			continue
		}

		given := map[string]bool{}
		args := "(" + propsFunc
		for {
			a := attrPattern.FindStringSubmatch(src[pos:])
			if a == nil {
				break
			}
			if given[a[1]] {
				return fail("<%s>: attribute %q is repeated", tag, a[1])
			}
			for _, act := range actionPattern.FindAllString(a[2], -1) {
				if k := keyword.FindStringSubmatch(act); k != nil {
					return fail("<%s>: attribute %q cannot contain {{%s}}; set a variable before the tag", tag, a[1], k[1])
				}
			}
			given[a[1]] = true
			args += fmt.Sprintf(" %q %s", a[1], argument(a[2]))
			pos += len(a[0])
		}
		end := tagEnd.FindStringSubmatch(src[pos:])
		if end == nil {
			rest := strings.TrimSpace(src[pos:min(len(src), pos+20)])
			if strings.HasPrefix(rest, "-") {
				return fail("<%s>: attribute names cannot contain \"-\"", tag)
			}
			return fail("malformed <%s>: unexpected %q", tag, rest)
		}
		pos += len(end[0])

		if !scan {
			c.used = c.used || c.file != name
			for _, a := range slices.Sorted(maps.Keys(given)) {
				if _, ok := c.attrs[a]; !ok && !c.open {
					return fail("<%s> has no attribute %q (it has: %s)", tag, a,
						strings.Join(slices.Sorted(maps.Keys(c.attrs)), ", "))
				}
			}
			for _, a := range slices.Sorted(maps.Keys(c.attrs)) {
				if given[a] {
					continue
				}
				if c.attrs[a] {
					return fail("<%s> needs attribute %q", tag, a)
				}
				args += fmt.Sprintf(" %q nil", a)
			}
			if end[1] == "" && !c.slot {
				return fail("<%s> has no <slot/>: write <%s />", tag, tag)
			}
		}
		args += ")"
		vals := args
		if end[1] == "" || c.slot {
			// Both templates must get the same values, even if computing them
			// again would give another result.
			vals = fmt.Sprintf("$_c%d", start)
			fmt.Fprintf(&out, `{{%s := %s}}`, vals, args)
		}
		fmt.Fprintf(&out, `{{template %q %s}}`, c.file, vals)
		if end[1] == "" {
			stack = append(stack, opened{tag, vals, args})
		} else if c.slot {
			fmt.Fprintf(&out, `{{template %q %s}}`, c.file+endSuffix, vals)
		}
		out.WriteString(newlines(src[start:pos]))
	}
	for _, o := range slices.Backward(stack) {
		if !strings.HasPrefix(o.tag, "{{") { // html/template reports the others
			return "", "", false, fmt.Errorf("%s: <%s> is never closed", name, o.tag)
		}
	}
	out.WriteString(src[pos:])
	if slot {
		return head, out.String(), true, nil
	}
	return out.String(), "", false, nil
}

// argument converts an attribute value to a template argument.
func argument(value string) string {
	if value == "" { // <Card open>
		return "true"
	}
	if value[0] == '{' { // title={{.Name}}
		return pipeline(value)
	}
	value = value[1 : len(value)-1]
	actions := actionPattern.FindAllStringIndex(value, -1)
	if len(actions) == 1 && actions[0][0] == 0 && actions[0][1] == len(value) {
		return pipeline(value) // title="{{.Name}}" keeps the type of .Name
	}
	quote := func(s string) string { return strconv.Quote(entity.ReplaceAllStringFunc(s, html.UnescapeString)) }
	if len(actions) == 0 { // title="Products"
		return quote(value)
	}
	args, pos := "("+textFunc, 0 // title="Hello {{.Name}}"
	for _, a := range actions {
		args += " " + quote(value[pos:a[0]]) + " " + pipeline(value[a[0]:a[1]])
		pos = a[1]
	}
	return args + " " + quote(value[pos:]) + ")"
}

// pipeline converts {{.Name}} to (.Name).
func pipeline(action string) string {
	s := strings.TrimSuffix(strings.TrimPrefix(action, "{{"), "}}")
	s = strings.TrimSpace(trimMarkers.ReplaceAllString(s, ""))
	if !strings.Contains(s, "`") {
		s = strings.ReplaceAll(s, "\n", " ") // newlines adds them back
	}
	return "(" + s + ")"
}

// attributes is the data of a component. Its own type tells it from a map that
// belongs to the caller, which must not be changed.
type attributes map[string]any

func newAttributes(pairs ...any) (attributes, error) { return dict(pairs...) }

// save and load carry a value from the last action before a slot to the first
// one after it. load removes it, so that the component never sees it.
func save(data any, key string, value any) string {
	if a, ok := data.(attributes); ok {
		a[key] = value
	}
	return ""
}

func load(data any, key string) any {
	a, _ := data.(attributes)
	value := a[key]
	delete(a, key)
	return value
}

// text joins values the way html/template prints them: it follows pointers,
// and nil is empty.
func text(values ...any) string {
	var b strings.Builder
	for _, value := range values {
		v := reflect.ValueOf(value)
		for v.Kind() == reflect.Pointer && !v.IsNil() {
			if _, ok := v.Interface().(fmt.Stringer); ok {
				break
			}
			if _, ok := v.Interface().(error); ok {
				break
			}
			v = v.Elem()
		}
		if !v.IsValid() || v.Kind() == reflect.Pointer && v.IsNil() {
			continue
		}
		fmt.Fprint(&b, v.Interface())
	}
	return b.String()
}

// newlines keeps line numbers right in errors, without any output.
func newlines(s string) string {
	n := strings.Count(s, "\n")
	if n == 0 {
		return ""
	}
	return "{{/*" + strings.Repeat("\n", n) + "*/}}"
}

// attrFinder finds the attributes that a component uses. One is optional if
// the component handles its absence: {{if .x}}, {{with .x}}, {{or .x "md"}}.
// {{if .x.Name}} and {{if gt (len .x) 0}} do not, as they fail on nil.
type attrFinder struct {
	used, optional map[string]bool
	open           bool
}

func (a *attrFinder) add(name string, test bool) {
	a.used[name] = true
	if test {
		a.optional[name] = true
	}
}

// visit walks n. In root, dot is the component's data; test is the condition
// of an if or with.
func (a *attrFinder) visit(n parse.Node, root, test bool) {
	branch := func(b *parse.BranchNode, inside, test bool) {
		a.visit(b.Pipe, root, test)
		a.visit(b.List, inside, false)
		if b.ElseList != nil {
			a.visit(b.ElseList, root, false)
		}
	}
	switch n := n.(type) {
	case *parse.ListNode:
		for _, child := range n.Nodes {
			a.visit(child, root, test)
		}
	case *parse.ActionNode:
		a.visit(n.Pipe, root, test)
	case *parse.TemplateNode:
		if n.Pipe != nil {
			a.visit(n.Pipe, root, test)
		}
	case *parse.IfNode:
		branch(&n.BranchNode, root, true)
	case *parse.WithNode:
		branch(&n.BranchNode, false, true)
	case *parse.RangeNode:
		branch(&n.BranchNode, false, false)
	case *parse.PipeNode:
		for _, cmd := range n.Cmds {
			test = test && acceptsNil(cmd)
		}
		for _, cmd := range n.Cmds {
			id, _ := cmd.Args[0].(*parse.IdentifierNode)
			for i, arg := range cmd.Args {
				fallback := id != nil && id.Ident == "or" && i < len(cmd.Args)-1
				a.visit(arg, root, test || fallback)
			}
		}
	case *parse.ChainNode:
		a.visit(n.Node, root, false)
	case *parse.DotNode:
		a.open = a.open || root
	case *parse.FieldNode:
		if root {
			a.add(n.Ident[0], test && len(n.Ident) == 1)
		}
	case *parse.VariableNode:
		if n.Ident[0] != "$" {
			return
		}
		if len(n.Ident) == 1 {
			a.open = true
			return
		}
		a.add(n.Ident[1], test && len(n.Ident) == 2)
	}
}

// acceptsNil reports whether a condition can receive nil without failing.
func acceptsNil(cmd *parse.CommandNode) bool {
	if id, ok := cmd.Args[0].(*parse.IdentifierNode); ok {
		return slices.Contains([]string{"and", "or", "not", "eq", "ne"}, id.Ident)
	}
	return len(cmd.Args) == 1
}
