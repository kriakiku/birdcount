package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

type element struct {
	name     string
	attrs    []xml.Attr
	children []any
}

var (
	placeholderRE = regexp.MustCompile(`\{\{\s*([a-z][a-z0-9_]*)(?::([a-z]+))?\s*\}\}`)
	errNotKnown   = errors.New("is not known yet")
)

const sizeMax = 4096

func qualified(n xml.Name) string {
	if n.Space != "" {
		return n.Space + ":" + n.Local
	}
	return n.Local
}

func parseSVG(data []byte) (*element, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var root *element
	var stack []*element
	for {
		token, err := dec.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := token.(type) {
		case xml.StartElement:
			el := &element{name: qualified(t.Name), attrs: append([]xml.Attr(nil), t.Attr...)}
			if len(stack) == 0 {
				if root != nil || el.name != "svg" {
					return nil, errors.New("the root must be one svg element")
				}
				root = el
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, el)
			}
			stack = append(stack, el)
		case xml.EndElement:
			if len(stack) == 0 || stack[len(stack)-1].name != qualified(t.Name) {
				return nil, fmt.Errorf("unexpected </%s>", qualified(t.Name))
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, string(t))
			}
		}
	}
	if root == nil || len(stack) > 0 {
		return nil, errors.New("the file is not complete")
	}
	return root, nil
}

func (e *element) write(out *bytes.Buffer) {
	out.WriteString("<" + e.name)
	for _, a := range e.attrs {
		out.WriteString(" " + qualified(a.Name) + `="`)
		_ = xml.EscapeText(out, []byte(a.Value))
		out.WriteString(`"`)
	}
	if len(e.children) == 0 {
		out.WriteString("/>")
		return
	}
	out.WriteString(">")
	for _, child := range e.children {
		switch c := child.(type) {
		case *element:
			c.write(out)
		case string:
			_ = xml.EscapeText(out, []byte(c))
		}
	}
	out.WriteString("</" + e.name + ">")
}

func (e *element) bytes() []byte {
	var out bytes.Buffer
	e.write(&out)
	return out.Bytes()
}

func (e *element) attr(name string) (string, bool) {
	for _, a := range e.attrs {
		if qualified(a.Name) == name {
			return a.Value, true
		}
	}
	return "", false
}

func (e *element) take(name string) (string, bool) {
	for i, a := range e.attrs {
		if qualified(a.Name) == name {
			e.attrs = append(e.attrs[:i:i], e.attrs[i+1:]...)
			return a.Value, true
		}
	}
	return "", false
}

func (e *element) each(visit func(*element) error) error {
	if err := visit(e); err != nil {
		return err
	}
	for _, child := range e.children {
		if c, ok := child.(*element); ok {
			if err := c.each(visit); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *element) check() error {
	for _, side := range []string{"width", "height"} {
		text, _ := e.attr(side)
		size, err := strconv.ParseFloat(strings.TrimSuffix(text, "px"), 64)
		if err != nil || !(size >= 1 && size <= sizeMax) {
			return fmt.Errorf("the svg element needs a %s from 1 to %d", side, sizeMax)
		}
	}
	return e.each(func(el *element) error {
		for _, a := range el.attrs {
			if a.Name.Local == "href" && !strings.HasPrefix(a.Value, "#") && !strings.HasPrefix(a.Value, "data:") {
				return errors.New("images must be embedded as data: addresses")
			}
		}
		return nil
	})
}

func (e *element) fill(values map[string]int64, allowed, texts map[string]string) error {
	if name, ok := e.attr("data-if"); ok {
		if _, known := allowed[name]; !known {
			return fmt.Errorf("data-if: %s is not listed in public", name)
		}
	}
	kept := e.children[:0]
	for _, child := range e.children {
		if c, ok := child.(*element); ok {
			if name, conditional := c.attr("data-if"); conditional {
				if _, listed := allowed[name]; listed && values[name] == 0 {
					continue
				}
			}
			if err := c.fill(values, allowed, texts); err != nil {
				return err
			}
			kept = append(kept, c)
			continue
		}
		text, err := substitute(child.(string), values, allowed, texts)
		if err != nil {
			return err
		}
		kept = append(kept, text)
	}
	e.children = kept
	e.take("data-if")
	for i := range e.attrs {
		value, err := substitute(e.attrs[i].Value, values, allowed, texts)
		if err != nil {
			return err
		}
		e.attrs[i].Value = value
	}
	return nil
}

func substitute(text string, values map[string]int64, allowed, texts map[string]string) (string, error) {
	var failed error
	out := placeholderRE.ReplaceAllStringFunc(text, func(match string) string {
		parts := placeholderRE.FindStringSubmatch(match)
		if textNames[parts[1]] {
			key := strings.TrimSuffix(parts[1]+":"+parts[2], ":")
			value, known := texts[key]
			if !known {
				failed = fmt.Errorf("%s: unknown format", key)
			} else if value == "" {
				failed = fmt.Errorf("%s %w", key, errNotKnown)
			}
			return value
		}
		value, known := values[parts[1]]
		if _, listed := allowed[parts[1]]; !listed {
			failed = fmt.Errorf("%s is not listed in public", parts[1])
			return ""
		}
		if !known {
			failed = fmt.Errorf("%s %w", parts[1], errNotKnown)
			return ""
		}
		switch parts[2] {
		case "":
			return grouped(value)
		case "short":
			return short(value)
		case "plain":
			return strconv.FormatInt(value, 10)
		}
		failed = fmt.Errorf("unknown format %q", parts[2])
		return ""
	})
	return out, failed
}

var textNames = map[string]bool{"today": true, "release": true}

func (c *collector) texts(p projectConfig) map[string]string {
	now := c.now()
	release := ""
	if st := c.st.Projects[p.Name]; st != nil {
		release = st.Latest
	}
	major, _, _ := strings.Cut(strings.TrimPrefix(release, "v"), ".")
	return map[string]string{
		"today:day": now.Format("2"), "today:weekday": now.Format("Mon"), "today:month": now.Format("Jan"),
		"release": release, "release:major": major,
	}
}

func grouped(n int64) string {
	text := strconv.FormatInt(n, 10)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}
	return text
}

func short(n int64) string {
	for _, unit := range []struct {
		size int64
		name string
	}{{1_000_000_000, "B"}, {1_000_000, "M"}, {1_000, "k"}} {
		if n >= unit.size {
			tenths := n / (unit.size / 10)
			if tenths >= 100 || tenths%10 == 0 {
				return strconv.FormatInt(tenths/10, 10) + unit.name
			}
			return fmt.Sprintf("%d.%d%s", tenths/10, tenths%10, unit.name)
		}
	}
	return strconv.FormatInt(n, 10)
}

type box struct{ x, width float64 }

type svgRow struct {
	el       *element
	gap      float64
	align    string
	anchor   float64
	anchored bool
	items    []*element
}

func (e *element) rows() (map[*element]*svgRow, error) {
	found := map[*element]*svgRow{}
	next := 0
	err := e.each(func(el *element) error {
		text, ok := el.take("data-row")
		if !ok {
			return nil
		}
		r := &svgRow{el: el, align: "start"}
		var err error
		if r.gap, err = strconv.ParseFloat(text, 64); err != nil {
			return fmt.Errorf("data-row: %q is not a number", text)
		}
		if align, ok := el.take("data-align"); ok {
			r.align = align
		}
		if r.align != "start" && r.align != "middle" && r.align != "end" {
			return fmt.Errorf("data-align: %q must be start, middle or end", r.align)
		}
		if at, ok := el.take("data-x"); ok {
			if r.anchor, err = strconv.ParseFloat(at, 64); err != nil {
				return fmt.Errorf("data-x: %q is not a number", at)
			}
			r.anchored = true
		}
		if r.align != "start" && !r.anchored {
			return errors.New("data-align needs data-x")
		}
		for i, child := range el.children {
			if c, ok := child.(*element); ok {
				item := &element{name: "g", attrs: []xml.Attr{{Name: xml.Name{Local: "id"}, Value: fmt.Sprintf("birdcount-%d", next)}}, children: []any{c}}
				next++
				el.children[i] = item
				r.items = append(r.items, item)
			}
		}
		found[el] = r
		return nil
	})
	return found, err
}

func (e *element) arrange(rows map[*element]*svgRow, boxes map[string]box) (left, width float64, isRow bool) {
	r := rows[e]
	if r == nil {
		for _, child := range e.children {
			if c, ok := child.(*element); ok {
				c.arrange(rows, boxes)
			}
		}
		return 0, 0, false
	}
	type placed struct {
		item *element
		box
	}
	var items []placed
	for _, item := range r.items {
		id, _ := item.attr("id")
		b, visible := boxes[id]
		if !visible {
			continue
		}
		if inner, ok := item.children[0].(*element); ok {
			if x, w, nested := inner.arrange(rows, boxes); nested {
				b = box{x, w}
			}
		}
		items = append(items, placed{item, b})
	}
	if len(items) == 0 {
		return 0, 0, true
	}
	total := r.gap * float64(len(items)-1)
	for _, p := range items {
		total += p.width
	}
	start := items[0].x
	if r.anchored {
		start = r.anchor
	}
	switch r.align {
	case "middle":
		start -= total / 2
	case "end":
		start -= total
	}
	x := start
	for _, p := range items {
		if shift := x - p.x; shift > 0.001 || shift < -0.001 {
			p.item.attrs = append(p.item.attrs, xml.Attr{Name: xml.Name{Local: "transform"}, Value: fmt.Sprintf("translate(%.3f 0)", shift)})
		}
		x += p.width + r.gap
	}
	return start, total, true
}

func parseBoxes(output []byte) (map[string]box, error) {
	boxes := map[string]box{}
	for line := range strings.Lines(string(output)) {
		parts := strings.Split(strings.TrimSpace(line), ",")
		if len(parts) != 5 || !strings.HasPrefix(parts[0], "birdcount-") {
			continue
		}
		x, errX := strconv.ParseFloat(parts[1], 64)
		w, errW := strconv.ParseFloat(parts[3], 64)
		if errX != nil || errW != nil {
			return nil, fmt.Errorf("unexpected answer of resvg: %q", line)
		}
		boxes[parts[0]] = box{x, w}
	}
	return boxes, nil
}
