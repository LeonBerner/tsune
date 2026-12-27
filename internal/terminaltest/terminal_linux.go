package terminaltest

import (
	"fmt"

	"golang.org/x/sys/unix"
)

const readsModes, setsModes = unix.TCGETS, unix.TCSETS

func unlock(screen int) (name string, err error) {
	if err := unix.IoctlSetPointerInt(screen, unix.TIOCSPTLCK, 0); err != nil {
		return "", err
	}
	number, err := unix.IoctlGetInt(screen, unix.TIOCGPTN)
	return fmt.Sprintf("/dev/pts/%d", number), err
}
