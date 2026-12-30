package core

import "os"

func commit(temp, path string, force bool) error {
	if force {
		return os.Rename(temp, path)
	}
	return os.Link(temp, path)
}
