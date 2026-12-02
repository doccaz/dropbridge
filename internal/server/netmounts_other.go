//go:build !linux

package server

import "errors"

func readMounts() ([]Mount, error)         { return nil, errors.New("mount information is only read on Linux") }
func diskSpace(path string) (int64, int64) { return 0, 0 }
