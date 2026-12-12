// Package migrations tells the System Check which schema version this code expects.
package migrations

import (
	"embed"
	"strconv"
	"strings"
)

//go:embed *.up.sql
var files embed.FS

// Latest is the newest migration's number.
func Latest() int64 {
	all, _ := files.ReadDir(".")
	var n int64
	for _, f := range all {
		if v, err := strconv.ParseInt(strings.SplitN(f.Name(), "_", 2)[0], 10, 64); err == nil && v > n {
			n = v
		}
	}
	return n
}

// LatestName is the newest migration's file name without ".up.sql".
func LatestName() string {
	all, _ := files.ReadDir(".")
	name, n := "", int64(-1)
	for _, f := range all {
		if v, err := strconv.ParseInt(strings.SplitN(f.Name(), "_", 2)[0], 10, 64); err == nil && v > n {
			name, n = strings.TrimSuffix(f.Name(), ".up.sql"), v
		}
	}
	return name
}
