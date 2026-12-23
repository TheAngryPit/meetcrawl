//go:build unix

package localfiles

import (
	"os"
	"syscall"
)

func openLocalFile(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
