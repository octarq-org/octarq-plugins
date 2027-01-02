package newsletter

import (
	"html"
	"net/url"
	"strings"
)

func renderSafeMarkdown(src string) string {
	normalized := strings.ReplaceAll(src, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")

	var out strings.Builder
	var para []string
	var listType string
	inCode := false
	var codeLines []string

	flushPara := func() {
		if len(para) == 0 {
			return
		}
		out.WriteString("<p>")
		out.WriteString(renderInlineMarkdown(strings.Join(para, "<br>")))
		out.WriteString("</p>\n")
		para = nil
	}

	closeList := func() {
		if listType != "" {
			out.WriteString("</" + listType + ">\n")
			listType = ""
		}
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "```") {
			flushPara()
			closeList()
			if inCode {
				out.WriteString("<pre><code>")
				out.WriteString(html.EscapeString(strings.Join(codeLines, "\n")))
				out.WriteString("</code></pre>\n")
				codeLines = nil
				inCode = false
			} else {
				inCode = true
				codeLines = nil
			}
			continue
		}

		if inCode {
			codeLines = append(codeLines, line)
			continue
		}

		if trimmed == "" {
			flushPara()
			closeList()
			continue
		}

		if level, text, ok := parseHeading(trimmed); ok {
			flushPara()
			closeList()
			tag := "h" + string(rune('0'+level))
			out.WriteString("<" + tag + ">")
			out.WriteString(renderInlineMarkdown(text))
			out.WriteString("</" + tag + ">\n")
			continue
		}

		if item, ok := parseUnorderedListItem(trimmed); ok {
			flushPara()
			if listType != "ul" {
				closeList()
				listType = "ul"
				out.WriteString("<ul>\n")
			}
			out.WriteString("<li>")
			out.WriteString(renderInlineMarkdown(item))
			out.WriteString("</li>\n")
			continue
		}

		if item, ok := parseOrderedListItem(trimmed); ok {
			flushPara()
			if listType != "ol" {
				closeList()
				listType = "ol"
				out.WriteString("<ol>\n")
			}
			out.WriteString("<li>")
			out.WriteString(renderInlineMarkdown(item))
			out.WriteString("</li>\n")
			continue
		}

		closeList()
		para = append(para, trimmed)
	}

	if inCode {
		out.WriteString("<pre><code>")
		out.WriteString(html.EscapeString(strings.Join(codeLines, "\n")))
		out.WriteString("</code></pre>\n")
	}
	flushPara()
	closeList()

	return strings.TrimSpace(out.String())
}

func parseHeading(line string) (int, string, bool) {
	level := 0
	for level < len(line) && level < 6 && line[level] == '#' {
		level++
	}
	if level == 0 || level >= len(line) || line[level] != ' ' {
		return 0, "", false
	}
	text := strings.TrimSpace(line[level+1:])
	if text == "" {
		return 0, "", false
	}
	return level, text, true
}

func parseUnorderedListItem(line string) (string, bool) {
	if len(line) >= 2 && (line[0] == '-' || line[0] == '*' || line[0] == '+') && line[1] == ' ' {
		return strings.TrimSpace(line[2:]), true
	}
	return "", false
}

func parseOrderedListItem(line string) (string, bool) {
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i == 0 || i+1 >= len(line) || line[i] != '.' || line[i+1] != ' ' {
		return "", false
	}
	return strings.TrimSpace(line[i+2:]), true
}

func renderInlineMarkdown(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if strings.HasPrefix(s[i:], "<br>") {
			b.WriteString("<br>")
			i += 4
			continue
		}
		if s[i] == '`' {
			if end := strings.IndexByte(s[i+1:], '`'); end >= 0 {
				b.WriteString("<code>")
				b.WriteString(html.EscapeString(s[i+1 : i+1+end]))
				b.WriteString("</code>")
				i += end + 2
				continue
			}
		}
		if s[i] == '[' {
			if label, rawURL, advance, ok := parseMarkdownLink(s[i:]); ok {
				if safeURL, valid := sanitizeLinkURL(rawURL); valid {
					b.WriteString(`<a href="`)
					b.WriteString(html.EscapeString(safeURL))
					b.WriteString(`" rel="noopener noreferrer">`)
					b.WriteString(html.EscapeString(label))
					b.WriteString(`</a>`)
				} else {
					b.WriteString(html.EscapeString(label))
				}
				i += advance
				continue
			}
		}
		if i+1 < len(s) && ((s[i] == '*' && s[i+1] == '*') || (s[i] == '_' && s[i+1] == '_')) {
			delim := s[i : i+2]
			if end := strings.Index(s[i+2:], delim); end > 0 {
				b.WriteString("<strong>")
				b.WriteString(renderInlineMarkdown(s[i+2 : i+2+end]))
				b.WriteString("</strong>")
				i += end + 4
				continue
			}
		}
		if s[i] == '*' || s[i] == '_' {
			delim := s[i]
			if end := strings.IndexByte(s[i+1:], delim); end > 0 {
				b.WriteString("<em>")
				b.WriteString(renderInlineMarkdown(s[i+1 : i+1+end]))
				b.WriteString("</em>")
				i += end + 2
				continue
			}
		}
		b.WriteString(html.EscapeString(s[i : i+1]))
		i++
	}
	return b.String()
}

func parseMarkdownLink(s string) (string, string, int, bool) {
	closeBracket := strings.IndexByte(s, ']')
	if closeBracket <= 1 || closeBracket+1 >= len(s) || s[closeBracket+1] != '(' {
		return "", "", 0, false
	}
	closeParen := strings.IndexByte(s[closeBracket+2:], ')')
	if closeParen < 0 {
		return "", "", 0, false
	}
	label := s[1:closeBracket]
	rawURL := strings.TrimSpace(s[closeBracket+2 : closeBracket+2+closeParen])
	return label, rawURL, closeBracket + 2 + closeParen + 1, true
}

func sanitizeLinkURL(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "mailto":
		if scheme == "mailto" && u.Opaque == "" {
			return "", false
		}
		if (scheme == "http" || scheme == "https") && u.Host == "" {
			return "", false
		}
		return u.String(), true
	default:
		return "", false
	}
}
