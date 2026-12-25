// Package disktest helps tests with the rights to files and with full disks.
package disktest

// Rights are what the current user may do with a file or folder.
type Rights int

const (
	AllRights Rights = iota
	ReadingOnly
	NoRights
)
