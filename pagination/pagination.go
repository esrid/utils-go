// Package pagination validates offset-based pagination query parameters.
package pagination

import (
	"fmt"
	"net/url"
	"strconv"
)

type Page struct {
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

// Parse reads ?limit= and ?offset=. Missing limit uses defaultLimit;
// missing offset uses zero. Invalid, duplicate or overly large values fail
// rather than being silently clamped. maxOffset bounds how many rows the
// database may have to skip.
func Parse(values url.Values, defaultLimit, maxLimit, maxOffset int) (Page, error) {
	if defaultLimit < 1 || maxLimit < 1 || defaultLimit > maxLimit || maxOffset < 0 {
		return Page{}, fmt.Errorf("pagination: invalid configured limits")
	}
	limit := defaultLimit
	offset := 0
	if raw, ok := values["limit"]; ok {
		if len(raw) != 1 {
			return Page{}, fmt.Errorf("pagination: limit must appear once")
		}
		n, err := strconv.Atoi(raw[0])
		if err != nil || n < 1 || n > maxLimit {
			return Page{}, fmt.Errorf("pagination: limit must be between 1 and %d", maxLimit)
		}
		limit = n
	}
	if raw, ok := values["offset"]; ok {
		if len(raw) != 1 {
			return Page{}, fmt.Errorf("pagination: offset must appear once")
		}
		n, err := strconv.Atoi(raw[0])
		if err != nil || n < 0 || n > maxOffset {
			return Page{}, fmt.Errorf("pagination: offset must be between 0 and %d", maxOffset)
		}
		offset = n
	}
	return Page{Limit: limit, Offset: offset}, nil
}
