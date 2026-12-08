package sysconfig

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/clbi/prowiki/internal/config"
)

// DefaultAppName is the name shown in the app until a superadmin or
// PROWIKI_APP_NAME sets another.
const DefaultAppName = "ProWiki"

// MaxAppNameLength is the longest app name, in characters.
const MaxAppNameLength = config.MaxAppNameLength

// MaxLogoBytes is the largest logo image.
const MaxLogoBytes = config.MaxLogoBytes

// LogoTypes are the image types accepted as logo, the same as for
// PROWIKI_LOGO_FILE.
var LogoTypes = func() []string {
	var out []string
	for _, ct := range config.LogoTypes {
		if !slices.Contains(out, ct) {
			out = append(out, ct)
		}
	}
	slices.Sort(out)
	return out
}()

// Name is the app name shown in the top left corner, on the sign-in page
// and in the browser tab.
func (v Values) Name() string {
	if n := strings.TrimSpace(v.AppName); n != "" {
		return n
	}
	return DefaultAppName
}

// LogoImage returns the custom logo, if one is set.
func (v Values) LogoImage() (contentType string, data []byte, ok bool) {
	if v.Logo == "" {
		return "", nil, false
	}
	ct, data, err := ParseLogo(v.Logo)
	if err != nil {
		return "", nil, false
	}
	return ct, data, true
}

// LogoVersion is a short hash of the logo that changes with it, for cache
// busting; empty when no logo is set.
func (v Values) LogoVersion() string {
	if v.Logo == "" {
		return ""
	}
	return logoHash(v.Logo)
}

func logoHash(dataURL string) string {
	sum := sha256.Sum256([]byte(dataURL))
	return hex.EncodeToString(sum[:6])
}

// LogoDataURL returns a data URL for an image of a logo type.
func LogoDataURL(contentType string, data []byte) string {
	return "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// ParseLogo checks a logo given as a base64 data URL and returns its
// content type and bytes.
func ParseLogo(dataURL string) (string, []byte, error) {
	rest, ok := strings.CutPrefix(dataURL, "data:")
	head, b64, found := strings.Cut(rest, ",")
	if !ok || !found {
		return "", nil, invalid("the logo must be an image data URL")
	}
	ct, enc, _ := strings.Cut(head, ";")
	ct = strings.ToLower(strings.TrimSpace(ct))
	if enc != "base64" {
		return "", nil, invalid("the logo must be base64 encoded")
	}
	known := false
	for _, t := range LogoTypes {
		known = known || t == ct
	}
	if !known {
		return "", nil, invalid("the logo must be a PNG, JPEG, GIF, WebP or SVG image")
	}
	if base64.StdEncoding.DecodedLen(len(b64)) > MaxLogoBytes+3 {
		return "", nil, invalid("the logo can be at most %d KB", MaxLogoBytes>>10)
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return "", nil, invalid("the logo is not valid base64")
	}
	if len(data) == 0 {
		return "", nil, invalid("the logo is empty")
	}
	if len(data) > MaxLogoBytes {
		return "", nil, invalid("the logo can be at most %d KB", MaxLogoBytes>>10)
	}
	return ct, data, nil
}

func validAppName(n string) error {
	if strings.TrimSpace(n) != n || n == "" {
		return invalid("the app name cannot be empty or start or end with spaces")
	}
	if utf8.RuneCountInString(n) > MaxAppNameLength {
		return invalid("the app name can be at most %d characters", MaxAppNameLength)
	}
	return nil
}

// validAccentColor accepts #rrggbb; reset returns to the default colour.
func validAccentColor(c string) error {
	if !config.ValidAccentColor(c) {
		return invalid("the accent colour must look like #1f6f8b")
	}
	return nil
}

// Accent is the accent colour as lower-case #rrggbb, or empty for the
// default.
func (v Values) Accent() string { return strings.ToLower(v.AccentColor) }

// logo is the custom logo image, kept as a data URL. Saving an empty
// value removes it, so the default logo shows again.
func logo() setting {
	return setting{
		name: Logo, env: []string{"PROWIKI_LOGO_FILE"},
		apply: func(v *Values, raw json.RawMessage, _ func(string) (string, bool)) error {
			if raw == nil {
				return nil
			}
			return json.Unmarshal(raw, &v.Logo)
		},
		patch: func(_ *Store, st *stored, raw json.RawMessage) error {
			var s string
			if err := json.Unmarshal(raw, &s); err != nil {
				return invalid("logo: %s", err.Error())
			}
			if s == "" {
				delete(st.Settings, Logo)
				return nil
			}
			if _, _, err := ParseLogo(s); err != nil {
				return err
			}
			st.set(Logo, s)
			return nil
		},
	}
}
