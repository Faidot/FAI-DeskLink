package main

// vmicInUse: on macOS a virtual microphone (BlackHole, Loopback…) is one device for playing and
// recording, so "is it running" also counts this app playing into it. It cannot tell, so the
// shared microphone is asked for whenever one is chosen here (as before).
func vmicInUse() (inUse, known bool) { return false, false }
