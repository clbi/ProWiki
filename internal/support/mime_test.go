package support

import (
	"strings"
	"testing"
	"time"
)

func crlf(s string) []byte { return []byte(strings.ReplaceAll(s, "\n", "\r\n")) }

func TestParsePlainReply(t *testing.T) {
	raw := crlf(`From: =?utf-8?q?Anna_=C3=85berg?= <Anna@Example.com>
To: Support <support@acme.se>
Cc: boss@example.com
Subject: SV: Re: Login fails [SUP-12]
Message-ID: <abc123@example.com>
In-Reply-To: <prowiki-1@acme.se>
References: <first@example.com> <prowiki-1@acme.se>
Date: Fri, 04 Dec 2026 10:00:00 +0100
Content-Type: text/plain; charset=iso-8859-1
Content-Transfer-Encoding: quoted-printable

Hej, det fungerar fortfarande inte f=F6r mig.

Den 3 dec. 2026 kl. 09:12 skrev Support <support@acme.se>:
> Testa att logga ut.
`)
	in, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if in.From != "anna@example.com" || in.FromName != "Anna Åberg" || in.MessageID != "abc123@example.com" || in.InReplyTo != "prowiki-1@acme.se" {
		t.Fatalf("%+v", in)
	}
	if len(in.References) != 2 || in.References[0] != "first@example.com" || len(in.Cc) != 1 || in.To[0] != "support@acme.se" {
		t.Fatalf("headers: %+v", in)
	}
	if in.Body != "Hej, det fungerar fortfarande inte för mig." {
		t.Fatalf("body %q", in.Body)
	}
	if !strings.HasPrefix(in.Quoted, "Den 3 dec.") || in.Auto {
		t.Fatalf("quoted %q", in.Quoted)
	}
	if CleanSubject(in.Subject) != "Login fails" {
		t.Fatalf("subject %q", CleanSubject(in.Subject))
	}
	if m := keyInSubject.FindStringSubmatch(in.Subject); m == nil || m[1] != "SUP-12" {
		t.Fatal("key not found in subject")
	}
}

func TestParseHTMLWithAttachment(t *testing.T) {
	raw := crlf(`From: bob@example.com
To: support@acme.se
Subject: Invoice
Message-ID: <m2@example.com>
Auto-Submitted: auto-replied
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary="b1"

--b1
Content-Type: multipart/alternative; boundary="b2"

--b2
Content-Type: text/html; charset=utf-8

<html><head><style>p{color:red}</style></head><body><p>Hello,</p><p>see the <a href="https://x.example/i">invoice</a>.</p><ul><li>One</li><li>Two</li></ul></body></html>
--b2--

--b1
Content-Type: application/pdf; name="inv.pdf"
Content-Disposition: attachment; filename="inv.pdf"
Content-Transfer-Encoding: base64

JVBERi0xLjQK
--b1--
`)
	in, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !in.Auto {
		t.Fatal("auto reply not detected")
	}
	if !strings.Contains(in.Body, "Hello,") || !strings.Contains(in.Body, "invoice (https://x.example/i)") || !strings.Contains(in.Body, "- One\n- Two") ||
		strings.Contains(in.Body, "color") {
		t.Fatalf("body %q", in.Body)
	}
	if len(in.Attachments) != 1 || in.Attachments[0].Name != "inv.pdf" || string(in.Attachments[0].Data) != "%PDF-1.4\n" {
		t.Fatalf("attachments %+v", in.Attachments)
	}
}

func TestSplitQuoted(t *testing.T) {
	cases := []struct{ in, body string }{
		{"Thanks!\n\nOn Tue, 1 Dec 2026 at 10:00, Support <s@a.se> wrote:\n> old", "Thanks!"},
		{"Fine.\n\n________________________________\nFrom: Support\nSent: today", "Fine."},
		{"Ok\n\nFrån: Support <s@a.se>\nSkickat: idag", "Ok"},
		{"Ok\n-----Original Message-----\nFrom: x", "Ok"},
		{"Line one\nFrom: the start, it was broken\nmore", "Line one\nFrom: the start, it was broken\nmore"},
		{"Answer inline:\n> question\nmy answer", "Answer inline:\n> question\nmy answer"},
		{"Top\n\n> quoted\n> more\n", "Top"},
	}
	for _, c := range cases {
		if body, _ := SplitQuoted(c.in); body != c.body {
			t.Errorf("SplitQuoted(%q) = %q, want %q", c.in, body, c.body)
		}
	}
}

func TestBuildMessage(t *testing.T) {
	b := string(BuildMessage(Outgoing{MessageID: "prowiki-1@acme.se", FromName: "Acme Support", From: "support@acme.se", To: []string{"a@example.com"},
		Cc: []string{"b@example.com"}, Subject: "Re: Inloggning [SUP-1]", Body: "Hej Anna,\nprova igen.", InReplyTo: "abc@example.com",
		References: []string{"first@example.com", "abc@example.com"}}, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)))
	for _, want := range []string{
		"From: \"Acme Support\" <support@acme.se>\r\n", "To: a@example.com\r\n", "Cc: b@example.com\r\n",
		"Message-ID: <prowiki-1@acme.se>\r\n", "In-Reply-To: <abc@example.com>\r\n", "References: <first@example.com> <abc@example.com>\r\n",
		"Subject: Re: Inloggning [SUP-1]\r\n", "Hej Anna,\r\nprova igen.",
	} {
		if !strings.Contains(b, want) {
			t.Errorf("missing %q in\n%s", want, b)
		}
	}
	in, err := Parse([]byte(b))
	if err != nil || in.Body != "Hej Anna,\nprova igen." || in.Subject != "Re: Inloggning [SUP-1]" {
		t.Fatalf("round trip: %v %+v", err, in)
	}
}

func TestKeywords(t *testing.T) {
	got := Keywords("Cannot reset password", "Hi, I tried to reset my password three times, but the reset email never arrives. Thanks", 5)
	want := []string{"cannot", "reset", "password", "tried", "three"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("got %v", got)
	}
}
