//go:build !linux

package server

import "errors"

func diskSpaceErr(path string) (int64, int64, error) { return 0, 0, errors.New("not supported") }
func deviceOf(path string) uint64                    { return 0 }
