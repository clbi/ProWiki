package backup

import (
	"strconv"

	"github.com/clbi/prowiki/internal/attachments"
)

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func dirStore(dir string) attachments.Store {
	st, err := attachments.NewLocal(dir)
	if err != nil {
		panic(err)
	}
	return st
}
