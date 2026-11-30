package main

import "errors"

// storeUpdatesURI opens Downloads and updates in the Microsoft Store app.
const storeUpdatesURI = "ms-windows-store://downloadsandupdates"

var errStoreUpdates = errors.New("this copy of FAI DeskLink comes from the Microsoft Store, which installs its updates")
