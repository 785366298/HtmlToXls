package core

import "os"

// Link is atomic and never replaces a concurrently created destination.
// The caller removes the extra temporary name through the same directory.
func (t *Output) publishNew(name string, _ os.FileInfo) (moved bool, err error) {
	return false, t.root.Link(name, t.name)
}
