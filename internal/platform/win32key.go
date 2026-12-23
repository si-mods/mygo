package platform

// Win32Key is what a Windows key message tells of a key, as a console's
// input record has it.
type Win32Key struct {
	// VirtualKey is the virtual-key code, 0 for a key of no message, and
	// ScanCode and Extended the scan code with its prefix.
	VirtualKey, ScanCode uint8
	Extended             bool
	// Char is the UTF-16 unit the key typed, of its release too; 0 for none.
	Char uint16
	// CapsLock and NumLock tell the locks that were on; CtrlRight and
	// AltRight that the right one of the keys was the one held.
	CapsLock, NumLock, CtrlRight, AltRight bool
}
