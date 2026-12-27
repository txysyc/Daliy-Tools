//go:build !windows

package donut

func detectSystemProxy() string {
	return ""
}
