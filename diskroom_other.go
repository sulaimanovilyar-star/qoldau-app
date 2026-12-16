//go:build !windows

package main

func diskFree(path string) (int64, bool) { return 0, false }
