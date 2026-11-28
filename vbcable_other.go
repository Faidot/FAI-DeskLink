//go:build !windows

package main

import "errors"

const vbCableSupported = false

func installVBCable() error { return errors.New("VB-CABLE is for Windows") }
