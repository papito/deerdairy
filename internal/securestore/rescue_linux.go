package securestore

import (
	"os"

	"golang.org/x/sys/unix"
)

// readInBlocks stops Linux from reading many blocks of a file at once, because one bad block makes all of them fail.
func readInBlocks(file *os.File) {
	descriptor := int(file.Fd())
	_ = unix.Fadvise(descriptor, 0, 0, unix.FADV_DONTNEED) // forgets blocks that already failed together
	_ = unix.Fadvise(descriptor, 0, 0, unix.FADV_RANDOM)
}
