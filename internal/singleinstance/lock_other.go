//go:build !windows && !unix

package singleinstance

import "os"

func tryLockFile(string) (*os.File, bool, error) {
	return nil, true, nil
}

func unlockFile(*os.File) error {
	return nil
}
