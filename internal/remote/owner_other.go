//go:build !unix

package remote

import "os"

func ownedByUs(os.FileInfo) bool { return false }
