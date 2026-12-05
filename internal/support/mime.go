package support

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/mail"
	"regexp"
	"strings"
	"time"

	_ "github.com/emersion/go-message/charset" // decode legacy charsets such as ISO-8859-1 and Windows-1252
	gomail "github.com/emersion/go-message/mail"
	"golang.org/x/net/html"
)

// Inbound is an email read from a mailbox.
type Inbound struct {
	MessageID  string
	InReplyTo  string
	References []string
	From       string
	FromName   string
	To         []string
	Cc         []string
	Subject    string
	Date       time.Time
	// Body is the new text of the message; Quoted is the earlier
	// conversation it quotes, split off so the ticket stays readable.
	Body   string
	Quoted string
	// Auto is set for automatic messages, such as out-of-office replies.
	Auto        bool
	Attachments []File
	// ExternalID is the provider's id of the message (Microsoft Graph).
	ExternalID string
}

// File is an attachment of an email.
type File struct {
	Name        string
	ContentType string
	Data        []byte
}

const (
	maxAttachment = 25 << 20
	maxBodyChars  = 100000
)

// Parse reads a raw RFC 5322 message.
func Parse(raw []byte) (Inbound, error) {
	r, err := gomail.CreateReader(bytes.NewReader(raw))
	if err != nil && r == nil {
		return Inbound{}, err
	}
	var in Inbound
	h := r.Header
	in.MessageID = cleanID(h.Get("Message-Id"))
	in.InReplyTo = cleanID(firstID(h.Get("In-Reply-To")))
	in.References = parseIDs(h.Get("References"))
	in.Subject, _ = h.Subject()
	in.Subject = strings.TrimSpace(in.Subject)
	if d, err := h.Date(); err == nil {
		in.Date = d
	}
	if from, err := h.AddressList("Reply-To"); err == nil && len(from) > 0 {
		in.From, in.FromName = strings.ToLower(from[0].Address), from[0].Name
	}
	if from, err := h.AddressList("From"); err == nil && len(from) > 0 {
		if in.From == "" {
			in.From = strings.ToLower(from[0].Address)
		}
		if from[0].Name != "" {
			in.FromName = from[0].Name
		}
	}
	in.To = addresses(h, "To")
	in.Cc = addresses(h, "Cc")
	auto := strings.ToLower(h.Get("Auto-Submitted"))
	prec := strings.ToLower(h.Get("Precedence"))
	in.Auto = (auto != "" && auto != "no") || prec == "auto_reply" || prec == "bulk" || prec == "junk" ||
		h.Get("X-Autoreply") != "" || h.Get("X-Autorespond") != ""

	var text, htmlBody string
	for {
		p, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if text != "" || htmlBody != "" {
				break // keep what was read from a broken message
			}
			return in, err
		}
		switch ph := p.Header.(type) {
		case *gomail.InlineHeader:
			ct, _, _ := ph.ContentType()
			b, err := io.ReadAll(io.LimitReader(p.Body, maxAttachment+1))
			if err != nil {
				continue
			}
			switch {
			case ct == "text/plain" && text == "":
				text = string(b)
			case ct == "text/html" && htmlBody == "":
				htmlBody = string(b)
			case !strings.HasPrefix(ct, "text/") && !strings.HasPrefix(ct, "multipart/") && len(b) <= maxAttachment:
				// An inline image or file.
				name := ""
				if _, params, err := ph.ContentDisposition(); err == nil {
					name = params["filename"]
				}
				if _, params, err := ph.ContentType(); err == nil && name == "" {
					name = params["name"]
				}
				if name == "" {
					name = "inline" + extFor(ct)
				}
				in.Attachments = append(in.Attachments, File{Name: name, ContentType: ct, Data: b})
			}
		case *gomail.AttachmentHeader:
			name, _ := ph.Filename()
			ct, _, _ := ph.ContentType()
			b, err := io.ReadAll(io.LimitReader(p.Body, maxAttachment+1))
			if err != nil || len(b) > maxAttachment {
				continue
			}
			if name == "" {
				name = "attachment" + extFor(ct)
			}
			in.Attachments = append(in.Attachments, File{Name: name, ContentType: ct, Data: b})
		}
	}
	if strings.TrimSpace(text) == "" && htmlBody != "" {
		text = HTMLToText(htmlBody)
	}
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\r\n", "\n"), "")
	in.Body, in.Quoted = SplitQuoted(text)
	in.Body = truncate(in.Body, maxBodyChars)
	in.Quoted = truncate(in.Quoted, maxBodyChars)
	return in, nil
}

func extFor(ct string) string {
	if exts, _ := mime.ExtensionsByType(ct); len(exts) > 0 {
		return exts[0]
	}
	return ""
}

func addresses(h gomail.Header, key string) []string {
	list, err := h.AddressList(key)
	if err != nil {
		return []string{}
	}
	out := []string{}
	for _, a := range list {
		out = append(out, strings.ToLower(a.Address))
	}
	return out
}

var idPattern = regexp.MustCompile(`<[^<>\s]+>`)

func cleanID(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "<")
	s = strings.TrimSuffix(s, ">")
	if len(s) > 500 {
		return ""
	}
	return s
}

func firstID(s string) string {
	if m := idPattern.FindString(s); m != "" {
		return m
	}
	return s
}

func parseIDs(s string) []string {
	out := []string{}
	for _, m := range idPattern.FindAllString(s, 50) {
		if id := cleanID(m); id != "" {
			out = append(out, id)
		}
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "\n[…]"
}

// quoteStart matches the line where a reply starts quoting the message it
// answers, in the forms common mail clients write, in English and Swedish.
var quoteStart = regexp.MustCompile(`(?i)^\s*(` +
	`on .{1,200}wrote:\s*$|` + // Gmail, Apple Mail, Thunderbird
	`den .{1,200}skrev .{0,200}:\s*$|` +
	`-{2,}\s*(original message|ursprungligt meddelande|forwarded message|vidarebefordrat meddelande)\s*-{2,}|` +
	`_{10,}\s*$|` + // Outlook separator line
	`(from|från):\s.+$)`)

// SplitQuoted splits an email's text into the new part and the quoted
// earlier conversation below it.
func SplitQuoted(text string) (body, quoted string) {
	lines := strings.Split(strings.TrimRight(text, "\n "), "\n")
	cut := -1
	for i, l := range lines {
		if i == 0 {
			continue // a message that starts with a header line is a forward
		}
		if quoteStart.MatchString(l) {
			// "From:" counts only after a blank line, as Outlook writes it.
			if lower := strings.ToLower(strings.TrimSpace(l)); strings.HasPrefix(lower, "from:") || strings.HasPrefix(lower, "från:") {
				if strings.TrimSpace(lines[i-1]) != "" && !strings.HasPrefix(strings.TrimSpace(lines[i-1]), "_") {
					continue
				}
			}
			cut = i
			break
		}
		if strings.HasPrefix(l, ">") {
			// A block of quoted lines that runs to the end.
			rest := true
			for _, r := range lines[i:] {
				if t := strings.TrimSpace(r); t != "" && !strings.HasPrefix(t, ">") {
					rest = false
					break
				}
			}
			if rest {
				cut = i
				break
			}
		}
	}
	if cut <= 0 {
		return strings.TrimSpace(text), ""
	}
	return strings.TrimSpace(strings.Join(lines[:cut], "\n")), strings.TrimSpace(strings.Join(lines[cut:], "\n"))
}

// HTMLToText turns an HTML email into readable plain text.
func HTMLToText(s string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	skip := 0
	var href []string
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return tidy(b.String())
		case html.TextToken:
			if skip == 0 {
				t := strings.Join(strings.Fields(string(z.Text())), " ")
				if t != "" {
					if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") && !strings.HasSuffix(b.String(), " ") {
						raw := string(z.Raw())
						if raw != "" && (raw[0] == ' ' || raw[0] == '\n' || raw[0] == '\t') {
							b.WriteByte(' ')
						}
					}
					b.WriteString(t)
				}
			}
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			tag := string(name)
			switch tag {
			case "style", "script", "head", "title":
				if tt == html.StartTagToken {
					skip++
				} else if tt == html.EndTagToken && skip > 0 {
					skip--
				}
			case "br":
				b.WriteString("\n")
			case "p", "div", "tr", "table", "h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "blockquote", "hr":
				b.WriteString("\n")
				if tt == html.EndTagToken && (tag == "p" || strings.HasPrefix(tag, "h")) {
					b.WriteString("\n")
				}
			case "li":
				if tt == html.StartTagToken {
					b.WriteString("\n- ")
				}
			case "td", "th":
				if tt == html.EndTagToken {
					b.WriteString(" ")
				}
			case "a":
				if tt == html.StartTagToken {
					link := ""
					for hasAttr {
						var k, v []byte
						k, v, hasAttr = z.TagAttr()
						if string(k) == "href" {
							link = string(v)
						}
					}
					href = append(href, link)
				} else if tt == html.EndTagToken && len(href) > 0 {
					link := href[len(href)-1]
					href = href[:len(href)-1]
					if strings.HasPrefix(link, "http") && !strings.HasSuffix(b.String(), link) {
						b.WriteString(" (" + link + ")")
					}
				}
			}
		}
	}
}

var blankLines = regexp.MustCompile(`\n{3,}`)

func tidy(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	return strings.TrimSpace(blankLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

// formatAddress writes a display name and address for a header.
func formatAddress(name, addr string) string {
	return (&mail.Address{Name: name, Address: addr}).String()
}
