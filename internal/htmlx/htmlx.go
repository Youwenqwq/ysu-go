// Package htmlx provides HTML parsing helpers for CAS login forms and HTML tables.
package htmlx

import (
	"strings"

	"golang.org/x/net/html"
)

// ExtractHiddenFields extracts <input type="hidden"> name(or id) -> value pairs.
// When cllt is non-empty, only forms containing <input name="cllt" value="<cllt>"> are inspected.
func ExtractHiddenFields(htmlStr string, cllt string) map[string]string {
	doc, err := html.Parse(strings.NewReader(htmlStr))
	if err != nil {
		return map[string]string{}
	}

	var forms []*html.Node
	var collectForms func(*html.Node)
	collectForms = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "form" {
			forms = append(forms, n)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collectForms(c)
		}
	}
	collectForms(doc)
	if len(forms) == 0 {
		forms = []*html.Node{doc}
	}

	if cllt != "" {
		filtered := make([]*html.Node, 0, len(forms))
		for _, f := range forms {
			if formHasCllt(f, cllt) {
				filtered = append(filtered, f)
			}
		}
		forms = filtered
	}

	fields := make(map[string]string)
	for _, container := range forms {
		var walkInputs func(*html.Node)
		walkInputs = func(n *html.Node) {
			if n.Type == html.ElementNode && n.Data == "input" {
				if strings.EqualFold(attr(n, "type"), "hidden") {
					key := attr(n, "name")
					if key == "" {
						key = attr(n, "id")
					}
					if key != "" {
						fields[key] = attr(n, "value")
					}
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walkInputs(c)
			}
		}
		walkInputs(container)
	}
	return fields
}

func formHasCllt(form *html.Node, cllt string) bool {
	found := false
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found {
			return
		}
		if n.Type == html.ElementNode && n.Data == "input" {
			if attr(n, "name") == "cllt" && attr(n, "value") == cllt {
				found = true
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(form)
	return found
}

// ExtractErrorMessage extracts the first non-empty error message from CAS error containers.
func ExtractErrorMessage(htmlStr string) string {
	doc, err := html.Parse(strings.NewReader(htmlStr))
	if err != nil {
		return ""
	}
	var match string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if match != "" {
			return
		}
		if n.Type == html.ElementNode {
			id := attr(n, "id")
			cls := " " + attr(n, "class") + " "
			if id == "showErrorTip" ||
				strings.Contains(cls, " form-errorTip ") ||
				strings.Contains(cls, " help-block ") ||
				strings.Contains(cls, " reauth_error_submit ") {
				if txt := strings.TrimSpace(textContent(n)); txt != "" {
					match = txt
					return
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return match
}

// TableData holds parsed rows and hyperlinks from an HTML <table>.
type TableData struct {
	Headers []string
	Rows    [][]string
	Links   [][]string
}

// ParseTables extracts all <table> elements into TableData slices.
func ParseTables(htmlStr string) []TableData {
	doc, err := html.Parse(strings.NewReader(htmlStr))
	if err != nil {
		return nil
	}
	var tables []TableData
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "table" {
			tables = append(tables, parseSingleTable(n))
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return tables
}

func parseSingleTable(tbl *html.Node) TableData {
	var td TableData
	var trs []*html.Node
	var collectTR func(*html.Node)
	collectTR = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "tr" {
			trs = append(trs, n)
			return
		}
		if n != tbl && n.Type == html.ElementNode && n.Data == "table" {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collectTR(c)
		}
	}
	collectTR(tbl)

	for _, tr := range trs {
		var cells []*html.Node
		for c := tr.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && (c.Data == "th" || c.Data == "td") {
				cells = append(cells, c)
			}
		}
		if len(cells) == 0 {
			continue
		}
		isHeader := true
		for _, cell := range cells {
			if cell.Data != "th" {
				isHeader = false
				break
			}
		}
		if isHeader && len(td.Headers) == 0 {
			for _, cell := range cells {
				td.Headers = append(td.Headers, collapseWS(textContent(cell)))
			}
			continue
		}
		row := make([]string, 0, len(cells))
		var rowLinks []string
		for _, cell := range cells {
			row = append(row, collapseWS(textContent(cell)))
			collectHrefs(cell, &rowLinks)
		}
		td.Rows = append(td.Rows, row)
		td.Links = append(td.Links, rowLinks)
	}
	return td
}

func collectHrefs(n *html.Node, out *[]string) {
	if n.Type == html.ElementNode && n.Data == "a" {
		if href := strings.TrimSpace(attr(n, "href")); href != "" {
			*out = append(*out, href)
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		collectHrefs(c, out)
	}
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func textContent(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			b.WriteString(cur.Data)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func collapseWS(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
