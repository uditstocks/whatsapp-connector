//go:build !windows

package main

import "errors"

func keepAwake() {}

func setAutostart(on bool) (string, error) {
	return "", errors.New("autostart is only built in on Windows; use your system's startup settings instead")
}
