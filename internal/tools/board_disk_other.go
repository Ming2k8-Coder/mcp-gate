//go:build !unix

package tools

func diskFreeBytes(string) (uint64, bool) {
	return 0, false
}
