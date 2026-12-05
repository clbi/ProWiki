package support

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/pages"
	"github.com/clbi/prowiki/internal/search"
)

// Labels of the pages that make up a support space's knowledge base.
const (
	// LabelFAQ marks FAQ articles: questions and their answers.
	LabelFAQ = "faq"
	// LabelGuidelines marks the reply guidelines (tone, promises, sign-off)
	// that AI drafts follow.
	LabelGuidelines = "support-guidelines"
)

// SeedSpace gives a new support space an FAQ with two example articles and
// reply guidelines.
func SeedSpace(ctx context.Context, db identity.DB, spaceID, spaceKey, userID string) error {
	md := func(s string) []byte { return pages.DocFromMarkdown(s, spaceKey) }
	root, err := pages.Create(ctx, db, spaceID, userID, pages.New{Title: "FAQ", Labels: []string{LabelFAQ}, Body: md(
		"Answers to common questions. Agents find them next to each ticket, and AI uses them to draft replies.\n\n" +
			"Add an article as a page under this one and give it the label faq. On a ticket that was answered well, Save as FAQ makes an article from it.")})
	if err != nil {
		return err
	}
	articles := []struct{ title, body string }{
		{"How do I reset my password?", "Go to the sign-in page and choose Forgot password. Enter your email address and follow the link in the email we send. The link works for 24 hours.\n\nIf no email arrives, check the spam folder, then contact support."},
		{"How quickly do you answer?", "We answer support questions within one working day, usually much faster. Urgent problems that stop your work are handled first."},
	}
	for _, a := range articles {
		if _, err := pages.Create(ctx, db, spaceID, userID, pages.New{ParentID: &root.ID, Title: a.title, Labels: []string{LabelFAQ}, Body: md(a.body)}); err != nil {
			return err
		}
	}
	_, err = pages.Create(ctx, db, spaceID, userID, pages.New{Title: "Reply guidelines", Labels: []string{LabelGuidelines}, Body: md(
		"How we answer customers. AI drafts follow this page too, so keep it short and concrete.\n\n" +
			"- Answer in the customer's language.\n" +
			"- Greet the customer by name when we know it.\n" +
			"- Be friendly and to the point; answer the question first.\n" +
			"- Never promise refunds, dates or features that are not decided.\n" +
			"- If something is unclear, ask one specific question.\n" +
			"- End with a short sign-off; the mailbox signature is added automatically.")})
	return err
}

var stopWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`the and for are but not you your yours with this that from have has had was were will would could should can
		what when where which who how why about into over than then them they their there here just also please thanks thank hello regards best
		och att det som för med den har inte till ett var jag vill kan ska skulle hur vad när där eller från fick finns inga ingen mitt min mina
		hej tack vänliga hälsningar mvh också bara efter innan sedan alla detta denna dessa några något vara blir blev gör göra`) {
		stopWords[w] = true
	}
}

// Keywords picks the words that best describe a support question: words of
// the subject first, then the most frequent words of the text.
func Keywords(subject, text string, n int) []string {
	words := func(s string) []string {
		var out []string
		for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
			return !(r == '-' || r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || r > 127)
		}) {
			w = strings.Trim(w, "-_")
			if utf8.RuneCountInString(w) >= 4 && !stopWords[w] && len(w) <= 40 {
				out = append(out, w)
			}
		}
		return out
	}
	var out []string
	add := func(w string) {
		for _, x := range out {
			if x == w {
				return
			}
		}
		out = append(out, w)
	}
	for _, w := range words(subject) {
		if len(out) < n {
			add(w)
		}
	}
	count := map[string]int{}
	order := []string{}
	for _, w := range words(text) {
		if count[w] == 0 {
			order = append(order, w)
		}
		count[w]++
	}
	sort.SliceStable(order, func(i, j int) bool { return count[order[i]] > count[order[j]] })
	for _, w := range order {
		if len(out) >= n {
			break
		}
		add(w)
	}
	return out
}

// Article is an FAQ article suggested for a ticket.
type Article struct {
	PageID  string `json:"pageId"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
	// Text is the article as Markdown, to insert into a reply.
	Text string `json:"text"`
}

// Similar is an earlier ticket like this one, with the answer it got.
type Similar struct {
	Key        string `json:"key"`
	Title      string `json:"title"`
	StatusName string `json:"statusName"`
	Answer     string `json:"answer"`
}

// Suggestions are knowledge that may help answer a ticket.
type Suggestions struct {
	Articles []Article `json:"articles"`
	Tickets  []Similar `json:"tickets"`
}

func plainSnippet(s string) string {
	return strings.NewReplacer(search.MarkStart, "", search.MarkEnd, "").Replace(s)
}

// question is what the customer asked: the ticket's title and the text of
// the latest email from them (or the description).
func question(ctx context.Context, db identity.DB, it items.Item) (string, error) {
	var body string
	err := db.QueryRow(ctx, `SELECT body FROM support_messages WHERE item_id = $1 AND direction = 'in' AND NOT auto
		ORDER BY created_at DESC LIMIT 1`, it.ID).Scan(&body)
	if errors.Is(err, pgx.ErrNoRows) {
		return pages.ToMarkdown(it.Description), nil
	}
	return body, err
}

// Suggest finds FAQ articles and answered tickets that match a ticket,
// among what the user may see.
func Suggest(ctx context.Context, db identity.DB, p auth.Principal, it items.Item, limit int) (Suggestions, error) {
	out := Suggestions{Articles: []Article{}, Tickets: []Similar{}}
	q, err := question(ctx, db, it)
	if err != nil {
		return out, err
	}
	words := strings.Join(Keywords(it.Title, q, 8), " ")
	if words == "" {
		return out, nil
	}
	faq, err := search.Search(ctx, db, p, search.Query{Text: words, Any: true, Kinds: []string{search.KindPage}, SpaceKey: it.SpaceKey,
		Label: LabelFAQ, Limit: limit + 1})
	if err != nil {
		return out, err
	}
	for _, r := range faq {
		pg, err := pages.Get(ctx, db, r.PageID)
		if err != nil {
			continue
		}
		if pg.ParentID == nil && len(faq) > 1 && strings.EqualFold(pg.Title, "FAQ") {
			continue // the FAQ's start page
		}
		if len(out.Articles) < limit {
			out.Articles = append(out.Articles, Article{PageID: pg.ID, Title: pg.Title, Snippet: plainSnippet(r.Snippet), Text: pages.ToMarkdown(pg.Body)})
		}
	}
	found, err := search.Search(ctx, db, p, search.Query{Text: words, Any: true, Kinds: []string{search.KindItem}, SpaceKey: it.SpaceKey, Limit: 20})
	if err != nil {
		return out, err
	}
	for _, r := range found {
		if r.ItemKey == it.Key || len(out.Tickets) >= limit {
			continue
		}
		var answer string
		err := db.QueryRow(ctx, `SELECT m.body FROM support_messages m JOIN items i ON i.id = m.item_id
			WHERE i.space_id = $1 AND i.number = $2 AND m.direction = 'out' AND m.status = 'sent' ORDER BY m.created_at DESC LIMIT 1`,
			it.SpaceID, itemNumber(r.ItemKey)).Scan(&answer)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return out, err
		}
		out.Tickets = append(out.Tickets, Similar{Key: r.ItemKey, Title: r.Title, StatusName: r.StatusName, Answer: answer})
	}
	return out, nil
}

func itemNumber(key string) int64 {
	_, n, _ := items.ParseKey(key)
	return n
}

// Guidelines returns the space's reply guidelines as Markdown, or "".
func Guidelines(ctx context.Context, db identity.DB, p auth.Principal, spaceKey string) (string, error) {
	res, err := search.Search(ctx, db, p, search.Query{Label: LabelGuidelines, Kinds: []string{search.KindPage}, SpaceKey: spaceKey, Limit: 3})
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, r := range res {
		pg, err := pages.Get(ctx, db, r.PageID)
		if err != nil {
			continue
		}
		b.WriteString(pages.ToMarkdown(pg.Body) + "\n")
	}
	return strings.TrimSpace(b.String()), nil
}

// FAQInput makes an FAQ article from a ticket.
type FAQInput struct {
	Title    string `json:"title"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

// FAQDefaults suggests an article from a ticket: its title, the customer's
// question and the last reply sent.
func FAQDefaults(ctx context.Context, db identity.DB, it items.Item) (FAQInput, error) {
	q, err := question(ctx, db, it)
	if err != nil {
		return FAQInput{}, err
	}
	var answer string
	err = db.QueryRow(ctx, `SELECT body FROM support_messages WHERE item_id = $1 AND direction = 'out' ORDER BY created_at DESC LIMIT 1`, it.ID).Scan(&answer)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return FAQInput{}, err
	}
	return FAQInput{Title: it.Title, Question: q, Answer: answer}, nil
}

// SaveFAQ adds an article to the space's FAQ, under its FAQ start page.
func SaveFAQ(ctx context.Context, db identity.DB, it items.Item, authorID string, in FAQInput) (pages.Page, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Answer = strings.TrimSpace(in.Answer)
	if in.Title == "" {
		return pages.Page{}, invalid("give the article a title")
	}
	if in.Answer == "" {
		return pages.Page{}, invalid("write the answer")
	}
	var rootID *string
	var id string
	err := db.QueryRow(ctx, `SELECT id FROM pages WHERE space_id = $1 AND deleted_at IS NULL AND parent_id IS NULL AND $2 = ANY(labels)
		ORDER BY created_at LIMIT 1`, it.SpaceID, LabelFAQ).Scan(&id)
	switch {
	case err == nil:
		rootID = &id
	case errors.Is(err, pgx.ErrNoRows):
		root, err := pages.Create(ctx, db, it.SpaceID, authorID, pages.New{Title: "FAQ", Labels: []string{LabelFAQ},
			Body: pages.DocFromText("Answers to common questions.")})
		if err != nil {
			return pages.Page{}, err
		}
		rootID = &root.ID
	default:
		return pages.Page{}, err
	}
	text := ""
	if q := strings.TrimSpace(in.Question); q != "" {
		text = "Question\n\n" + q + "\n\nAnswer\n\n"
	}
	text += in.Answer + fmt.Sprintf("\n\nFrom ticket %s.", it.Key)
	return pages.Create(ctx, db, it.SpaceID, authorID, pages.New{ParentID: rootID, Title: in.Title, Labels: []string{LabelFAQ}, Body: pages.DocFromText(text)})
}

// DraftPrompt builds the request for an AI reply draft: the system prompt
// and the material about the ticket.
func DraftPrompt(ctx context.Context, db identity.DB, p auth.Principal, it items.Item, spaceName, instructions string) (system, user string, sources Suggestions, err error) {
	conv, err := Conversation(ctx, db, it.ID)
	if err != nil {
		return "", "", sources, err
	}
	sources, err = Suggest(ctx, db, p, it, 4)
	if err != nil {
		return "", "", sources, err
	}
	guide, err := Guidelines(ctx, db, p, it.SpaceKey)
	if err != nil {
		return "", "", sources, err
	}
	system = `You draft replies to customer support emails for the support team of "` + spaceName + `". An agent reviews and edits your draft before it is sent.
- Answer the customer's latest message. Use the FAQ articles and earlier answers when they apply, and do not invent facts, prices, dates or promises.
- When the material does not hold the answer, say what you need to know, or leave a clear placeholder in square brackets for the agent, such as [check the delivery date].
- Write in the language the customer writes in.
- Write plain text for an email: no Markdown headings, no subject line, and no signature block (it is added automatically).
- Reply with the email text only.`
	if guide != "" {
		system += "\n\nThe team's reply guidelines:\n" + guide
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Ticket %s: %s\nStatus: %s\n", it.Key, it.Title, it.StatusName)
	if name, _ := it.Fields["requester_name"].(string); name != "" {
		fmt.Fprintf(&b, "Customer: %s\n", name)
	}
	if len(conv) == 0 {
		fmt.Fprintf(&b, "\nThe customer's question:\n%s\n", clip(pages.ToMarkdown(it.Description), 6000))
	} else {
		b.WriteString("\nConversation, oldest first:\n")
		start := max(0, len(conv)-10)
		for _, m := range conv[start:] {
			who := "Customer (" + firstNonEmpty(m.FromName, m.From) + ")"
			if m.Direction == "out" {
				who = "Support"
			}
			fmt.Fprintf(&b, "\n--- %s, %s:\n%s\n", who, m.CreatedAt.Format("2006-01-02 15:04"), clip(m.Body, 6000))
		}
	}
	if len(sources.Articles) > 0 {
		b.WriteString("\nFAQ articles that may help:\n")
		for _, a := range sources.Articles {
			fmt.Fprintf(&b, "\n### %s\n%s\n", a.Title, clip(a.Text, 4000))
		}
	}
	if len(sources.Tickets) > 0 {
		b.WriteString("\nAnswers to similar earlier tickets:\n")
		for _, t := range sources.Tickets {
			fmt.Fprintf(&b, "\n### %s %s\n%s\n", t.Key, t.Title, clip(t.Answer, 3000))
		}
	}
	if s := strings.TrimSpace(instructions); s != "" {
		fmt.Fprintf(&b, "\nThe agent's instructions for this reply: %s\n", clip(s, 2000))
	}
	b.WriteString("\nDraft the reply to the customer's latest message.")
	return system, b.String(), sources, nil
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + " […]"
}
