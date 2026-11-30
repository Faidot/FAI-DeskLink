//go:build !store

package main

// storeBuild is true only in the Microsoft Store (MSIX) build, see store_on.go.
const storeBuild = false
