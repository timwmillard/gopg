// Package conv converts between int64 row IDs and the string IDs used in
// APIs.
//
// It's much smaller than golite's conv: Postgres has real booleans and
// timestamps, and the sqlc.yaml in samples/todo maps nullable columns to
// pointers and timestamptz to time.Time, so those need no conversion.
package conv

import "strconv"

// ParseID parses a string ID from the API (or URL path) into an int64 row
// ID.
func ParseID(s string) (int64, error) {
	return strconv.ParseInt(s, 10, 64)
}

// FormatID formats an int64 row ID as a string for the API.
func FormatID(id int64) string {
	return strconv.FormatInt(id, 10)
}
