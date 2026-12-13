//go:build !windows

package main

const desktopSupported = false

func runDesktop(string, <-chan struct{}) error { return nil }
