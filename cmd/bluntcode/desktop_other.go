//go:build !windows

package main

const desktopSupported = false

func prepareDesktop() bool                          { return false }
func desktopError(error)                            {}
func focusDesktop(int) bool                         { return false }
func runDesktop(string, int, <-chan struct{}) error { return nil }
