package main

// Neutral key codes are indexes into keyTable. Layout assumed: US/ANSI.
type keyDef struct {
	name string
	vk   uint16 // Windows virtual key (0 = none)
	ext  bool   // Windows extended-key flag
	mac  int    // macOS virtual keycode (-1 = none)
}

var keyTable []keyDef
var byName = map[string]int{}
var byVK = map[uint32]int{}
var byMac = map[int]int{}

func init() {
	add := func(n string, vk uint16, ext bool, mac int) {
		keyTable = append(keyTable, keyDef{n, vk, ext, mac})
	}
	letters := "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	macLetters := []int{0, 11, 8, 2, 14, 3, 5, 4, 34, 38, 40, 37, 46, 45, 31, 35, 12, 15, 1, 17, 32, 9, 13, 7, 16, 6}
	for i := range letters {
		add(string(letters[i]), uint16(0x41+i), false, macLetters[i])
	}
	macDigits := []int{29, 18, 19, 20, 21, 23, 22, 26, 28, 25}
	for i := 0; i < 10; i++ {
		add(string(rune('0'+i)), uint16(0x30+i), false, macDigits[i])
	}
	macF := []int{122, 120, 99, 118, 96, 97, 98, 100, 101, 109, 103, 111}
	for i := 0; i < 12; i++ {
		add("F"+string(rune('0'+(i+1)/10))+string(rune('0'+(i+1)%10)), uint16(0x70+i), false, macF[i])
	}
	macNum := []int{82, 83, 84, 85, 86, 87, 88, 89, 91, 92}
	for i := 0; i < 10; i++ {
		add("Num"+string(rune('0'+i)), uint16(0x60+i), false, macNum[i])
	}
	for _, k := range []keyDef{
		{"Enter", 0x0D, false, 36}, {"NumEnter", 0x0D, true, 76}, {"Esc", 0x1B, false, 53},
		{"Backspace", 0x08, false, 51}, {"Tab", 9, false, 48}, {"Space", 0x20, false, 49}, {"Caps", 0x14, false, 57},
		{"Minus", 0xBD, false, 27}, {"Equal", 0xBB, false, 24}, {"LBracket", 0xDB, false, 33}, {"RBracket", 0xDD, false, 30},
		{"Backslash", 0xDC, false, 42}, {"Semicolon", 0xBA, false, 41}, {"Quote", 0xDE, false, 39},
		{"Comma", 0xBC, false, 43}, {"Period", 0xBE, false, 47}, {"Slash", 0xBF, false, 44}, {"Grave", 0xC0, false, 50},
		{"Left", 0x25, true, 123}, {"Up", 0x26, true, 126}, {"Right", 0x27, true, 124}, {"Down", 0x28, true, 125},
		{"Insert", 0x2D, true, 114}, {"Delete", 0x2E, true, 117}, {"Home", 0x24, true, 115}, {"End", 0x23, true, 119},
		{"PageUp", 0x21, true, 116}, {"PageDown", 0x22, true, 121},
		{"LShift", 0xA0, false, 56}, {"RShift", 0xA1, false, 60}, {"LCtrl", 0xA2, false, 59}, {"RCtrl", 0xA3, true, 62},
		{"LAlt", 0xA4, false, 58}, {"RAlt", 0xA5, true, 61}, {"LMeta", 0x5B, true, 55}, {"RMeta", 0x5C, true, 54},
		{"Menu", 0x5D, true, -1},
		{"NumMul", 0x6A, false, 67}, {"NumAdd", 0x6B, false, 69}, {"NumSub", 0x6D, false, 78}, {"NumDot", 0x6E, false, 65},
		{"NumDiv", 0x6F, true, 75}, {"NumLock", 0x90, false, 71}, {"PrintScr", 0x2C, true, 105},
		{"ScrollLock", 0x91, false, 107}, {"Pause", 0x13, false, 113},
	} {
		keyTable = append(keyTable, k)
	}
	for i, k := range keyTable {
		byName[k.name] = i
		if k.vk != 0 {
			byVK[vkKey(uint32(k.vk), k.ext)] = i
		}
		if k.mac >= 0 {
			byMac[k.mac] = i
		}
	}
}

func vkKey(vk uint32, ext bool) uint32 {
	if ext {
		return vk | 1<<16
	}
	return vk
}

func keyFromVK(vk uint32, ext bool) int {
	if c, ok := byVK[vkKey(vk, ext)]; ok {
		return c
	}
	if c, ok := byVK[vkKey(vk, !ext)]; ok {
		return c
	}
	return -1
}

// swapCtrlMeta exchanges Ctrl and Cmd/Win so Cmd+C on a Mac keyboard becomes Ctrl+C on Windows and vice versa.
func swapCtrlMeta(code int) int {
	if code < 0 || code >= len(keyTable) {
		return code
	}
	pairs := map[string]string{"LCtrl": "LMeta", "LMeta": "LCtrl", "RCtrl": "RMeta", "RMeta": "RCtrl"}
	if o, ok := pairs[keyTable[code].name]; ok {
		return byName[o]
	}
	return code
}
