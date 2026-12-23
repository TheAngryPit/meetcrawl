//go:build !unix

package localfiles

import "os"

func openLocalFile(root *os.Root, name string) (*os.File, error) {
	return root.Open(name)
}
