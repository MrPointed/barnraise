//go:build !unix

package app

import "os"

// fileGID is "" where files have no unix group.
func fileGID(os.FileInfo) string { return "" }
