//go:build store

package main

// Microsoft Store build (go build -tags store, packaged as MSIX by packaging/msix/build-msix.ps1).
// The Store installs and updates the app, starts it at sign-in (startup task in the manifest) and
// adds the firewall rule (also in the manifest), so the app's own updater and the admin prompts
// for those are turned off. See packaging/msix/README.md.
const storeBuild = true
