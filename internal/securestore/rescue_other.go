//go:build !linux

package securestore

import "os"

func readInBlocks(*os.File) {}
