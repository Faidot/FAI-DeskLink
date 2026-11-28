package main

// Platform is implemented per OS (plat_darwin.go, plat_windows.go).
type Platform interface {
	CheckPermission() error
	Bounds() (minx, miny, maxx, maxy int) // union of all screens
	// Capture (host side). Events are delivered to capMove/capButton/capWheel/capKey.
	StartCapture() error
	SetRemote(on bool) // host: cursor is now controlling the other machine
	SetCursor(x, y int)
	// Injection (client side).
	Move(x, y, dx, dy int)
	Button(b int, down bool) // 0 L, 1 R, 2 M, 3 X1, 4 X2
	Wheel(dx, dy int)        // 120 = one notch, positive = up/right
	Key(code int, down bool)
	// File drag across screens. DragBegin is called when the left button goes down;
	// DragFiles returns the files being dragged since then (nil when it is not a file drag).
	DragBegin()
	DragFiles() []string
	// Clipboard (text only; "\n" newlines).
	ClipGet() string
	ClipSet(s string)
}

var plat Platform
