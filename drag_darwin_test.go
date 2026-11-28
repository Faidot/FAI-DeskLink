package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ebitengine/purego/objc"
)

// Uses the real macOS drag pasteboard (no mouse or keyboard events are sent).
func TestMacDragPasteboard(t *testing.T) {
	m := newPlatform().(*macPlat)
	dir := t.TempDir()
	f := filepath.Join(dir, "my file.txt")
	os.WriteFile(f, []byte("x"), 0o644)
	m.DragBegin()
	if got := m.DragFiles(); got != nil {
		t.Fatalf("no drag started, got %v", got)
	}
	defer objcPool()()
	sel := objc.RegisterName
	str := objc.ID(objc.GetClass("NSString")).Send(sel("stringWithUTF8String:"), f)
	url := objc.ID(objc.GetClass("NSURL")).Send(sel("fileURLWithPath:"), str)
	arr := objc.ID(objc.GetClass("NSArray")).Send(sel("arrayWithObject:"), url)
	pb := dragBoard()
	pb.Send(sel("clearContents"))
	pb.Send(sel("writeObjects:"), arr)
	got := m.DragFiles()
	resolved, _ := filepath.EvalSymlinks(f)
	if len(got) != 1 {
		t.Fatalf("want 1 file, got %v", got)
	}
	r2, _ := filepath.EvalSymlinks(got[0])
	if r2 != resolved {
		t.Fatalf("want %s, got %s", resolved, got[0])
	}
}
