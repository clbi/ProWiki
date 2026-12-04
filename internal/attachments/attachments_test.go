package attachments

import "testing"

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{
		"report.pdf":           "report.pdf",
		"../../etc/passwd":     "passwd",
		`C:\Users\a\photo.png`: "photo.png",
		"a\"b\x00c.txt":        "abc.txt",
		"  ":                   "",
	} {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDetectTypeAndInline(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n0000")
	if got := detectType("x.txt", "text/plain", png); got != "image/png" {
		t.Errorf("png sniffed as %q", got)
	}
	html := []byte("<html><script>alert(1)</script></html>")
	if got := detectType("evil.png", "image/png", html); Inline(got) {
		t.Errorf("html content type %q must not be inline", got)
	}
	if got := detectType("style.css", "", []byte("a { color: red }")); got != "text/css; charset=utf-8" {
		t.Errorf("css detected as %q", got)
	}
	if Inline("image/svg+xml") {
		t.Error("svg must not be inline")
	}
}
