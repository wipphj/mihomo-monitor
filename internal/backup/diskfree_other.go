//go:build !linux

package backup

func diskFreeBytes(dir string) (uint64, bool) {
	return 0, false
}
