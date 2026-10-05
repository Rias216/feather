//go:build !windows

package apphost

import "fmt"

type pointerContext struct{}

func (p *pointerContext) cancel() {}
func (p *pointerContext) send(root nativeHandle, req Request) error {
	return fmt.Errorf("native pointer input requires Windows")
}
func sendWindowWheel(root nativeHandle, x, y float64, amount int, horizontal bool) error {
	return fmt.Errorf("native wheel input requires Windows")
}
func resizeWindowClient(root nativeHandle, width, height int) error {
	return fmt.Errorf("native window sizing requires Windows")
}
