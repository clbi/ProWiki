package security

import (
	"bytes"
	"encoding/json"
	"html"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Finding is one suspicious pattern found in a request or upload.
type Finding struct {
	Event    string   `json:"event"`
	Severity Severity `json:"severity"`
	Where    string   `json:"where"`             // e.g. "path", "query:q", "body:title", "file"
	Excerpt  string   `json:"excerpt,omitempty"` // short piece of the matched input
}

type rule struct {
	event    string
	severity Severity
	re       *regexp.Regexp
}

// Patterns for script injection and SQL injection in input values.
var inputRules = []rule{
	{"input.xss", SeverityMedium, regexp.MustCompile(`(?i)<\s*/?\s*(script|iframe|object|embed|applet|meta|base|form)\b`)},
	{"input.xss", SeverityMedium, regexp.MustCompile(`(?i)<[a-z!/][^>]*\bon[a-z]{3,}\s*=`)},
	{"input.xss", SeverityMedium, regexp.MustCompile(`(?i)(java|vb)script\s*:|data\s*:\s*text/html|\bsrcdoc\s*=|expression\s*\(|document\.(cookie|domain)|\bon(error|load)\s*=`)},
	{"input.sqli", SeverityMedium, regexp.MustCompile(`(?i)['"]\s*\)?\s*(or|and)\s+['"]?[\w]+['"]?\s*(=|like)\s*['"]?[\w]+`)},
	{"input.sqli", SeverityMedium, regexp.MustCompile(`(?i)\bunion(\s+all)?\s+select\b`)},
	{"input.sqli", SeverityMedium, regexp.MustCompile(`(?i);\s*(drop|truncate|alter)\s+(table|database|schema)\b|;\s*delete\s+from\b|;\s*shutdown\b`)},
	{"input.sqli", SeverityMedium, regexp.MustCompile(`(?i)\bpg_sleep\s*\(|\bwaitfor\s+delay\s+'|\bbenchmark\s*\(\s*\d|\bxp_cmdshell\b|\binformation_schema\.|\bpg_catalog\.pg_`)},
	{"input.sqli", SeverityLow, regexp.MustCompile(`(?i)'\s*(--|#|/\*)\s*$|'\s*;\s*--`)},
	{"input.template_injection", SeverityMedium, regexp.MustCompile(`(?i)\$\{\s*jndi\s*:|\{\{\s*[\w.]*(constructor|__proto__|config|self)\b`)},
	{"input.prototype_pollution", SeverityLow, regexp.MustCompile(`__proto__|constructor\s*\[\s*['"]?prototype`)},
}

// Patterns that only make sense in a URL.
var traversalRule = regexp.MustCompile(`(?i)(\.\.|%2e%2e|%252e%252e|\.%2e|%2e\.)(/|\\|%2f|%5c|%252f|$)|%00|\x00|/etc/(passwd|shadow|hosts)\b|\bwin\.ini\b|c:\\windows`)
var commandRule = regexp.MustCompile("(?i)(;|\\||&&|`|\\$\\()\\s*(cat|wget|curl|bash|sh|nc|ping|id|whoami|uname|powershell|cmd)\\b")

// Paths that vulnerability scanners try and ProWiki never serves.
var probeRule = regexp.MustCompile(`(?i)(^|/)(\.env|\.git|\.svn|\.hg|\.aws|\.ssh|\.ds_store|\.htaccess|\.htpasswd|wp-admin|wp-login|wp-content|wp-includes|xmlrpc\.php|wordpress|phpmyadmin|pma|cgi-bin|actuator|server-status|vendor/phpunit|boaform|hnap1|solr|jmx-console|manager/html|console|telescope|_profiler|config\.json|web\.config|id_rsa|backup\.(sql|zip|tar)|dump\.sql)(/|$|\.)|\.(php|asp|aspx|jsp|cgi|pl|env|bak|sql)$`)

// Parameters whose values are credentials or one-time codes: never logged.
func sensitiveName(name string) bool {
	n := strings.ToLower(name)
	for _, s := range []string{"password", "passwd", "secret", "token", "apikey", "api_key", "authorization", "cookie", "hash", "privatekey", "private_key", "credential"} {
		if strings.Contains(n, s) {
			return true
		}
	}
	return n == "code" || n == "state" || n == "code_verifier" || n == "key" || n == "otp"
}

// InspectText returns the injection patterns found in one input value.
func InspectText(where, value string) []Finding {
	if len(value) < 4 {
		return nil
	}
	if len(value) > 64<<10 {
		value = value[:64<<10]
	}
	var out []Finding
	seen := map[string]bool{}
	for _, v := range variants(value) {
		for _, r := range inputRules {
			if seen[r.event] {
				continue
			}
			if loc := r.re.FindStringIndex(v); loc != nil {
				seen[r.event] = true
				out = append(out, Finding{Event: r.event, Severity: r.severity, Where: where, Excerpt: excerpt(v, loc)})
			}
		}
	}
	return out
}

// variants returns value as sent and decoded once from URL and HTML
// encoding, which attackers use to hide payloads.
func variants(value string) []string {
	out := []string{value}
	if strings.ContainsAny(value, "%+") {
		if d, err := url.QueryUnescape(value); err == nil && d != value {
			out = append(out, d)
		}
	}
	if strings.Contains(value, "&") {
		if d := html.UnescapeString(value); d != value {
			out = append(out, d)
		}
	}
	return out
}

func excerpt(s string, loc []int) string {
	start, end := loc[0]-20, loc[1]+40
	if start < 0 {
		start = 0
	}
	if end > len(s) {
		end = len(s)
	}
	return Truncate(s[start:end], 120)
}

// InspectURL looks for path traversal, scanner probes, command injection
// and injection payloads in a request's path and query. rawPath is the
// path as sent (escaped), rawQuery the query string.
func InspectURL(rawPath, rawQuery string) []Finding {
	var out []Finding
	if loc := traversalRule.FindStringIndex(rawPath); loc != nil {
		out = append(out, Finding{Event: "request.path_traversal", Severity: SeverityHigh, Where: "path", Excerpt: excerpt(rawPath, loc)})
	}
	if p, err := url.PathUnescape(rawPath); err == nil {
		if loc := probeRule.FindStringIndex(p); loc != nil && !strings.HasPrefix(p, "/api/") {
			out = append(out, Finding{Event: "request.probe", Severity: SeverityLow, Where: "path", Excerpt: excerpt(p, loc)})
		}
		if p != rawPath && len(out) == 0 {
			if loc := traversalRule.FindStringIndex(p); loc != nil {
				out = append(out, Finding{Event: "request.path_traversal", Severity: SeverityHigh, Where: "path", Excerpt: excerpt(p, loc)})
			}
		}
		out = append(out, InspectText("path", p)...)
	}
	if rawQuery == "" {
		return out
	}
	if loc := traversalRule.FindStringIndex(rawQuery); loc != nil {
		out = append(out, Finding{Event: "request.path_traversal", Severity: SeverityHigh, Where: "query"})
	}
	// Go rejects ";" as a separator; keep it as part of the value instead.
	values, err := url.ParseQuery(strings.ReplaceAll(rawQuery, ";", "%3B"))
	if err != nil {
		out = append(out, Finding{Event: "request.malformed", Severity: SeverityLow, Where: "query"})
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		where := "query:" + Truncate(name, 40)
		if sensitiveName(name) {
			continue
		}
		for _, v := range values[name] {
			if loc := traversalRule.FindStringIndex(v); loc != nil {
				out = append(out, Finding{Event: "request.path_traversal", Severity: SeverityHigh, Where: where, Excerpt: excerpt(v, loc)})
			}
			if loc := commandRule.FindStringIndex(v); loc != nil {
				out = append(out, Finding{Event: "input.command_injection", Severity: SeverityMedium, Where: where, Excerpt: excerpt(v, loc)})
			}
			out = append(out, InspectText(where, v)...)
		}
	}
	return out
}

// InspectJSON looks for injection payloads in the string values of a JSON
// body. Values under sensitive keys (passwords, tokens) are skipped. A body
// that is not valid JSON is reported as malformed.
func InspectJSON(body []byte) []Finding {
	if len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return []Finding{{Event: "request.malformed", Severity: SeverityLow, Where: "body"}}
	}
	var out []Finding
	seen := map[string]bool{}
	var walk func(key string, v any, depth int)
	walk = func(key string, v any, depth int) {
		if depth > 64 || len(out) >= 10 {
			return
		}
		switch t := v.(type) {
		case map[string]any:
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if sensitiveName(k) {
					continue
				}
				walk(k, t[k], depth+1)
			}
		case []any:
			for _, e := range t {
				walk(key, e, depth+1)
			}
		case string:
			for _, f := range InspectText("body:"+Truncate(key, 40), t) {
				if !seen[f.Event+f.Where] {
					seen[f.Event+f.Where] = true
					out = append(out, f)
				}
			}
		}
	}
	walk("", v, 0)
	return out
}

// Extensions of files that run code when opened on a desktop or server.
var executableExt = map[string]bool{
	".exe": true, ".dll": true, ".com": true, ".scr": true, ".msi": true, ".msp": true, ".bat": true, ".cmd": true,
	".ps1": true, ".psm1": true, ".vbs": true, ".vbe": true, ".js": true, ".jse": true, ".wsf": true, ".wsh": true,
	".hta": true, ".cpl": true, ".jar": true, ".sh": true, ".bash": true, ".php": true, ".phtml": true, ".jsp": true,
	".asp": true, ".aspx": true, ".cgi": true, ".pl": true, ".py": true, ".rb": true, ".lnk": true, ".reg": true,
	".app": true, ".dmg": true, ".pkg": true, ".deb": true, ".rpm": true, ".apk": true, ".elf": true, ".so": true,
}

// Extensions whose content should sniff as a matching family.
var expectedFamily = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".bmp": "image/bmp", ".ico": "image/", ".pdf": "application/pdf", ".zip": "application/zip",
	".docx": "application/zip", ".xlsx": "application/zip", ".pptx": "application/zip", ".odt": "application/zip",
	".txt": "text/plain", ".csv": "text/plain", ".md": "text/plain", ".json": "text/plain",
	".mp3": "audio/", ".wav": "audio/", ".mp4": "video/", ".webm": "video/",
}

var activeContentRule = regexp.MustCompile(`(?i)<\s*script\b|\bon[a-z]{3,}\s*=|javascript\s*:|<\s*iframe\b|<\s*foreignobject\b|<\s*embed\b|<\s*object\b`)

// InspectUpload looks for executables, disguised files, active content in
// SVG and HTML files and odd file names. sniffed is the type detected from
// the content (http.DetectContentType).
func InspectUpload(filename, declared, sniffed string, data []byte) []Finding {
	var out []Finding
	name := strings.ToLower(filename)
	ext := path.Ext(name)
	if strings.ContainsAny(filename, "/\\\x00") || strings.Contains(filename, "..") {
		out = append(out, Finding{Event: "upload.bad_filename", Severity: SeverityMedium, Where: "filename", Excerpt: Truncate(filename, 120)})
	}
	if magic := executableMagic(data); magic != "" {
		out = append(out, Finding{Event: "upload.executable", Severity: SeverityHigh, Where: "content", Excerpt: magic})
	} else if executableExt[ext] {
		out = append(out, Finding{Event: "upload.executable", Severity: SeverityMedium, Where: "filename", Excerpt: Truncate(filename, 120)})
	}
	// invoice.pdf.exe and the like.
	if parts := strings.Split(name, "."); len(parts) > 2 && executableExt["."+parts[len(parts)-1]] {
		if _, ok := expectedFamily["."+parts[len(parts)-2]]; ok {
			out = append(out, Finding{Event: "upload.double_extension", Severity: SeverityHigh, Where: "filename", Excerpt: Truncate(filename, 120)})
		}
	}
	if want, ok := expectedFamily[ext]; ok && len(data) > 0 && !strings.HasPrefix(sniffed, want) {
		// Text formats sniff as text/plain or similar; only flag binary
		// formats that do not match, or text files holding binary data.
		if !(strings.HasPrefix(want, "text/") && strings.HasPrefix(sniffed, "text/")) &&
			!(want == "application/zip" && sniffed == "application/octet-stream" && len(data) < 4) {
			out = append(out, Finding{Event: "upload.type_mismatch", Severity: SeverityMedium, Where: "content",
				Excerpt: Truncate(ext+" file with "+sniffed+" content", 120)})
		}
	}
	isMarkup := ext == ".svg" || ext == ".html" || ext == ".htm" || ext == ".xhtml" || ext == ".xml" ||
		strings.HasPrefix(sniffed, "text/html") || strings.HasPrefix(sniffed, "text/xml") || strings.Contains(declared, "svg") || strings.Contains(declared, "html")
	if isMarkup {
		head := data
		if len(head) > 1<<20 {
			head = head[:1<<20]
		}
		if loc := activeContentRule.FindIndex(head); loc != nil {
			out = append(out, Finding{Event: "upload.active_content", Severity: SeverityHigh, Where: "content", Excerpt: excerpt(string(head), loc)})
		}
	}
	if d := strings.ToLower(declared); d != "" && ext != "" {
		if strings.Contains(d, "x-msdownload") || strings.Contains(d, "x-executable") || strings.Contains(d, "x-sh") || strings.Contains(d, "x-php") {
			if !executableExt[ext] {
				out = append(out, Finding{Event: "upload.type_mismatch", Severity: SeverityMedium, Where: "declared type", Excerpt: Truncate(declared, 80)})
			}
		}
	}
	return out
}

func executableMagic(data []byte) string {
	switch {
	case len(data) >= 2 && data[0] == 'M' && data[1] == 'Z':
		return "Windows executable (MZ header)"
	case bytes.HasPrefix(data, []byte("\x7fELF")):
		return "Linux executable (ELF header)"
	case bytes.HasPrefix(data, []byte{0xfe, 0xed, 0xfa, 0xce}), bytes.HasPrefix(data, []byte{0xfe, 0xed, 0xfa, 0xcf}),
		bytes.HasPrefix(data, []byte{0xce, 0xfa, 0xed, 0xfe}), bytes.HasPrefix(data, []byte{0xcf, 0xfa, 0xed, 0xfe}):
		return "macOS executable (Mach-O header)"
	case bytes.HasPrefix(data, []byte("#!")):
		return "script with interpreter line (#!)"
	}
	return ""
}

// Worst returns the most severe finding's event and severity.
func Worst(fs []Finding) (string, Severity) {
	best := -1
	var ev string
	var sev Severity
	for _, f := range fs {
		if r := Rank(f.Severity); r > best {
			best, ev, sev = r, f.Event, f.Severity
		}
	}
	return ev, sev
}

// Describe gives a short human-readable message for an event name.
func Describe(event string) string {
	if d, ok := descriptions[event]; ok {
		return d
	}
	return event
}

var descriptions = map[string]string{
	"input.xss":                   "Script injection (XSS) attempt in input",
	"input.sqli":                  "SQL injection attempt in input",
	"input.command_injection":     "Command injection attempt in input",
	"input.template_injection":    "Template or JNDI injection attempt in input",
	"input.prototype_pollution":   "Prototype pollution attempt in input",
	"request.path_traversal":      "Path traversal attempt",
	"request.probe":               "Request for a path that vulnerability scanners try",
	"request.malformed":           "Malformed request",
	"request.odd_method":          "Unusual HTTP method",
	"upload.executable":           "Executable file uploaded",
	"upload.double_extension":     "File disguised with a double extension",
	"upload.type_mismatch":        "File content does not match its name or declared type",
	"upload.active_content":       "SVG or HTML file with scripts or event handlers uploaded",
	"upload.bad_filename":         "Upload with a path or control characters in its file name",
	"auth.login_failed":           "Failed sign-in",
	"auth.login":                  "Signed in",
	"auth.rate_limited":           "Sign-in blocked after repeated failures",
	"auth.disabled_account":       "Sign-in to a disabled account",
	"auth.invalid_token":          "Request with an invalid or expired API token",
	"auth.token_wrong_audience":   "MCP-only OAuth token used for the API",
	"auth.read_only_token":        "Write attempt with a read-only token",
	"auth.csrf":                   "Cookie request without the CSRF header",
	"auth.sso_failed":             "Single sign-on failed",
	"auth.password_reset_request": "Password reset requested",
	"auth.password_set":           "Password set with a one-time link",
	"access.denied":               "Request denied for lack of permission",
	"security.throttled":          "Too many suspicious requests from one address",
	"security.alert":              "Many suspicious events from one address",
	"ip.block":                    "Address blocked",
	"ip.unblock":                  "Address unblocked",
}
