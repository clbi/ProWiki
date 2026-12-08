package server

import (
	"os"
	"strings"
	"testing"
)

// The default logo is the web app's favicon; the server keeps a copy so it
// can serve the logo without the built frontend. They must not drift apart.
func TestDefaultLogoIsFavicon(t *testing.T) {
	favicon, err := os.ReadFile("../../web/public/favicon.svg")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(favicon)) != defaultLogo {
		t.Fatal("defaultLogo in api_system.go differs from web/public/favicon.svg; copy the favicon over")
	}
}
