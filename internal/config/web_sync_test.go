package config

import (
	"os"
	"regexp"
	"strconv"
	"testing"
)

// The settings page checks the backup passphrase length before saving, so
// its copy of the limit must match the server's.
func TestWebBackupPassphraseLimit(t *testing.T) {
	src, err := os.ReadFile("../../web/src/lib/backup.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`export const MIN_PASSPHRASE = (\d+)`).FindSubmatch(src)
	if m == nil {
		t.Fatal("MIN_PASSPHRASE not found in web/src/lib/backup.ts")
	}
	if n, _ := strconv.Atoi(string(m[1])); n != MinBackupPassphrase {
		t.Fatalf("web/src/lib/backup.ts has MIN_PASSPHRASE = %d, the server MinBackupPassphrase = %d", n, MinBackupPassphrase)
	}
}
