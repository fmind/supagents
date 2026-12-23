//go:build windows

package supagents_test

import "errors"

func makeFIFO(_ string, _ uint32) error {
	return errors.New("POSIX FIFOs are not supported on Windows")
}
