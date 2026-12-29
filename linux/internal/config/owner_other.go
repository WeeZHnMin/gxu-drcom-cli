//go:build !unix

package config

import "os"

func inheritOwner(tmp string, old os.FileInfo) {}
