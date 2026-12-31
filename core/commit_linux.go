package core

import "os"

func (t *Output) openForPublish(name string) (*os.File, error) {
	return t.root.Open(name)
}

// Link is atomic and never replaces a concurrently created destination.
// The caller removes the extra temporary name through the same directory.
func (t *Output) publishNew(name string, _ *os.File) (moved bool, err error) {
	return false, t.root.Link(name, t.name)
}
