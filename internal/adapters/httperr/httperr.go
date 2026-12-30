// Package httperr answers unexpected failures without describing them: the
// cause goes to the log, the client only learns that something broke.
package httperr

import (
	"log/slog"
	"net/http"
)

func Internal(w http.ResponseWriter, err error) {
	slog.Error("request failed", "error", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}
