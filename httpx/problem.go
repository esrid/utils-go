package httpx

import (
	"cmp"
	"fmt"
	"net/http"
)

// Problem represents RFC 9457 Problem Details. Do not put secret or internal
// error messages into Detail: this data is returned to the caller.
type Problem struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Status   int    `json:"status"`
	Detail   string `json:"detail,omitempty"`
	Instance string `json:"instance,omitempty"`
}

func WriteProblem(w http.ResponseWriter, p Problem) error {
	if p.Status < 400 || p.Status > 599 {
		return fmt.Errorf("httpx: invalid problem status %d", p.Status)
	}
	p.Type = cmp.Or(p.Type, "about:blank")
	p.Title = cmp.Or(p.Title, http.StatusText(p.Status))
	return writeJSON(w, p.Status, "application/problem+json", p)
}
