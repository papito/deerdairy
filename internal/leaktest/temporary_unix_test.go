//go:build unix

package leaktest

import "syscall"

// temporaryFiles returns the content of files that are deleted but still open in this process. SQLite deletes its temporary files as
// soon as it has opened them, so they are in no folder.
func temporaryFiles() (contents [][]byte) {
	for file := range 1024 {
		var info syscall.Stat_t
		if err := syscall.Fstat(file, &info); err != nil || info.Nlink > 0 || info.Mode&syscall.S_IFMT != syscall.S_IFREG {
			continue
		}
		content := make([]byte, info.Size)
		n, _ := syscall.Pread(file, content, 0)
		contents = append(contents, content[:max(n, 0)])
	}
	return contents
}
